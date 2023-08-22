//go:build consulent
// +build consulent

package area

import (
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/armon/go-metrics"
	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/yamux"

	"github.com/hashicorp/consul/agent/pool"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/tlsutil"
)

const (
	defaultTimeout = 10 * time.Second
)

// RPCPing uses a provided pooler to send out a RPC Ping.
type RPCPing struct {
	pool RPCPingPool
}

type RPCPingPool interface {
	GetConnectionForPing(dc string, addr string) (net.Conn, error)
}

func NewRPCPing(pool RPCPingPool) *RPCPing {
	return &RPCPing{pool: pool}
}

func (p *RPCPing) Ping(dc, _ string, addr net.Addr) (bool, error) {
	conn, err := p.pool.GetConnectionForPing(dc, addr.String())
	if err != nil {
		return false, err
	}
	defer conn.Close()

	codec := msgpackrpc.NewCodecFromHandle(true, true, conn, structs.MsgpackHandle)
	var reply struct{}
	err = msgpackrpc.CallWithCodec(codec, "Status.Ping", struct{}{}, &reply)
	return err == nil, err
}

type Pooler interface {
	RPCPingPool
	GetConnection(dc, addr string) (net.Conn, error)
}

// PoolChoser decides which connection pool to use based on canMultiplex
// function that it gets passed.
type PoolChoser struct {
	mux          sync.RWMutex
	canMultiplex func(dc, addr string) bool
	pools        map[string]Pooler
}

func NewPoolChoser(dc string, srcAddr *net.TCPAddr, tlsConfigurator *tlsutil.Configurator, logger *log.Logger, fn func(dc, addr string) bool) *PoolChoser {
	p := PoolChoser{
		canMultiplex: fn,
		pools: map[string]Pooler{
			"compat":    NewNoPool(dc, srcAddr, tlsConfigurator),
			"multiplex": NewYamuxPool(dc, srcAddr, tlsConfigurator, logger),
		},
	}
	return &p
}

// GetConnection dc is the peerDatacenter of the network area. It is not
// necessarily the datacenter the connection is going to. Could be the local
// datacenter too.
func (p *PoolChoser) GetConnection(dc, addr string) (net.Conn, error) {
	return p.choose(dc, addr).GetConnection(dc, addr)
}

func (p *PoolChoser) GetConnectionForPing(dc, addr string) (net.Conn, error) {
	return p.choose(dc, addr).GetConnectionForPing(dc, addr)
}

func (p *PoolChoser) choose(dc, addr string) Pooler {
	p.mux.RLock()
	defer p.mux.RUnlock()
	if p.canMultiplex(dc, addr) {
		return p.pools["multiplex"]
	}
	return p.pools["compat"]
}

func emitMetric(v int32, dc, addr, pool string, tls bool) {
	t := "off"
	if tls {
		t = "on"
	}
	metrics.SetGaugeWithLabels([]string{"area", "connections", "outgoing"}, float32(v), []metrics.Label{{Name: "src_dc", Value: dc}, {Name: "dst_addr", Value: addr}, {Name: "pool", Value: pool}, {Name: "tls", Value: t}})
}

func dial(srcAddr net.Addr, dc, addr string, tlsConfigurator *tlsutil.Configurator) (net.Conn, error) {
	d := net.Dialer{LocalAddr: srcAddr, Timeout: defaultTimeout}
	conn, err := d.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		tcp.SetKeepAlive(true)
		tcp.SetNoDelay(true)
	}

	if tlsConfigurator.UseTLS(dc) {
		if _, err := conn.Write([]byte{byte(pool.RPCTLS)}); err != nil {
			conn.Close()
			return nil, err
		}
		if conn, err = tlsConfigurator.OutgoingRPCWrapper()(dc, conn); err != nil {
			// the connection got closed already by tlsConfigurator
			return nil, err
		}
	}
	return conn, nil
}

// NoPool doesn't pool connections, it just dials.
type NoPool struct {
	dc                  string
	srcAddr             *net.TCPAddr
	tlsConfigurator     *tlsutil.Configurator
	outgoingConnections int32
}

func NewNoPool(dc string, srcAddr *net.TCPAddr, tlsConfigurator *tlsutil.Configurator) *NoPool {
	return &NoPool{
		dc:              dc,
		srcAddr:         srcAddr,
		tlsConfigurator: tlsConfigurator,
	}
}

func (p *NoPool) GetConnection(dc, addr string) (net.Conn, error) {
	conn, err := dial(p.srcAddr, dc, addr, p.tlsConfigurator)
	if err != nil {
		return nil, err
	}

	emitMetric(atomic.AddInt32(&p.outgoingConnections, 1), p.dc, addr, "singleplex", p.tlsConfigurator.UseTLS(dc))
	return conn, nil
}

// GetConnectionForPing establishes a connection and then sends pool.RPCConsul
// so that requests to the connection are routed correctly.
func (p *NoPool) GetConnectionForPing(dc string, addr string) (net.Conn, error) {
	conn, err := p.GetConnection(dc, addr)
	if err != nil {
		return nil, err
	}

	if _, err := conn.Write([]byte{byte(pool.RPCConsul)}); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, err
}

// YamuxPool is a connection pool implementation based on yamux.
type YamuxPool struct {
	mux                 sync.RWMutex
	dc                  string
	logger              *log.Logger
	sessions            map[string]*yamux.Session
	sessionsGroup       singleflight.Group
	srcAddr             *net.TCPAddr
	tlsConfigurator     *tlsutil.Configurator
	outgoingConnections int32
}

func NewYamuxPool(dc string, srcAddr *net.TCPAddr, tlsConfigurator *tlsutil.Configurator, logger *log.Logger) *YamuxPool {
	return &YamuxPool{
		dc:              dc,
		logger:          logger,
		sessions:        map[string]*yamux.Session{},
		sessionsGroup:   singleflight.Group{},
		srcAddr:         srcAddr,
		tlsConfigurator: tlsConfigurator,
	}
}

func (p *YamuxPool) newSession(dc, addr string) (*yamux.Session, error) {
	conn, err := dial(p.srcAddr, dc, addr, p.tlsConfigurator)
	if err != nil {
		return nil, err
	}
	if _, err := conn.Write([]byte{byte(pool.RPCMultiplexV2)}); err != nil {
		conn.Close()
		return nil, err
	}
	conf := yamux.DefaultConfig()
	conf.LogOutput = nil // must be set to nil to use Logger
	conf.Logger = p.logger
	conf.StreamOpenTimeout = 15 * time.Second

	session, err := yamux.Client(conn, conf)
	if err != nil {
		conn.Close()
		return nil, err
	}

	go func() {
		emitMetric(atomic.AddInt32(&p.outgoingConnections, 1), p.dc, addr, "multiplex", p.tlsConfigurator.UseTLS(dc))
		<-session.CloseChan()
		emitMetric(atomic.AddInt32(&p.outgoingConnections, -1), p.dc, addr, "multiplex", p.tlsConfigurator.UseTLS(dc))
	}()
	return session, nil
}

// key needs to account for the ability to use TLS as well in case of a reload.
func (p *YamuxPool) key(dc, addr string) string {
	k := addr
	if p.tlsConfigurator.UseTLS(dc) {
		k = k + "-tls"
	}
	return k
}

func (p *YamuxPool) getSession(dc, addr string) (*yamux.Session, error) {
	k := p.key(dc, addr)
	// read lock to try to get the session
	p.mux.RLock()
	session, ok := p.sessions[k]
	p.mux.RUnlock()
	if !ok || session.IsClosed() {
		// the session group will ensure that only one session is created by target host
		// while not locking the whole pool for other hosts
		newSession, err, _ := p.sessionsGroup.Do(k, func() (interface{}, error) {
			s, err := p.newSession(dc, addr)
			return s, err
		})
		if err != nil {
			return nil, err
		}
		// it's important to lock after creating the new session
		// to avoid locking the entire pool while trying to connect to a remote location,
		// which could potentially take a long time
		p.mux.Lock()
		session = newSession.(*yamux.Session)
		p.sessions[k] = session
		p.mux.Unlock()
	}
	return session, nil
}

func (p *YamuxPool) GetConnection(dc, addr string) (net.Conn, error) {
	session, err := p.getSession(dc, addr)
	if err != nil {
		return nil, err
	}

	conn, err := session.Open()
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// GetConnectionForPing is the same as GetConnection. This method exists to
// satisfy an interface where other implementations may require different
// behaviour.
func (p *YamuxPool) GetConnectionForPing(dc string, addr string) (net.Conn, error) {
	return p.GetConnection(dc, addr)
}
