// +build consulent

package area

import (
	"net"
	"time"
)

// Pool is used to dial out to another area to perform gossip.
type Pool interface {
	DialTimeout(datacenter, nodeName, addr string, timeout time.Duration) (net.Conn, error)
}
