//go:build consulent
// +build consulent

// The gossip endpoint is a special non-RPC endpoint that supports virtual
// "gossip networks" over Consul's stream handler. This is used to support
// Consul's network areas and simplifies their operation by only requiring
// connectivity to the RPC socket (possibly w/TLS).
package consul

import (
	"net"
	"strings"
)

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
				s.logger.Debug("Ignored gossip message", "conn", logConn(conn), "error", err)
			} else {
				s.logger.Error("Gossip RPC error", "conn", logConn(conn), "error", err)
			}
		}
	}()
}
