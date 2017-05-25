// The gossip endpoint is a special non-RPC endpoint that supports virtual
// "gossip networks" over Consul's stream handler. This is used to support
// Consul's network areas and simplifies their operation by only requiring
// connectivity to the RPC socket (possibly w/TLS).
package consul

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// GossipDialer adapts the area's pool interface onto our connection pool, and
// keeps the details of the RPC byte out of that layer.
type GossipDialer struct {
	pool *ConnPool
}

// DialTimeout connects to the remote server's RPC endpoint and sends the gossip
// byte to set the stream mode.
func (g *GossipDialer) DialTimeout(datacenter string, addr string, timeout time.Duration) (net.Conn, error) {
	target, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve %q: %v", addr, err)
	}

	// TODO (slackpad) - Set this to false when merging, but we should
	// improve the TLS support for network areas to make sure that we can
	// transition these without a down time as well.
	const useTLS = false
	conn, _, err := g.pool.DialTimeout(datacenter, target, timeout, useTLS)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to %q: %v", addr, err)
	}

	if _, err := conn.Write([]byte{byte(rpcGossip)}); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to write stream type: %v", err)
	}

	return conn, nil
}

// handleGossipConn is used to dispatch gossip for network areas which use the
// RPC multiplexer to run gossip over tagged virtual networks. The gossip RPC
// stream byte has already been read from the connection by the time this gets
// called.
func (s *Server) handleGossipConn(conn net.Conn) {
	go func() {
		// We don't defer the close here - the gossip network guarantees
		// it will close unless Dispatch() returns an error.
		if err := s.gossipNetwork.Dispatch(conn); err != nil {
			conn.Close()

			// We can get a few stray messages after a leave, so we
			// treat unknown tag errors special and don't spam the
			// logs.
			if strings.Contains(err.Error(), "no area found for tag") {
				s.logger.Printf("[DEBUG] consul.rpc: Ignored gossip message: %v %s", err, logConn(conn))
			} else {
				s.logger.Printf("[ERR] consul.rpc: Gossip RPC error: %v %s", err, logConn(conn))
			}
		}
	}()
}
