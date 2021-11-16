//go:build consulent
// +build consulent

package area

import (
	"net"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
)

func TestHeader_MsgpackEncodeDecode(t *testing.T) {
	in := &Header{
		Tag:  "dc1-dc2",
		Type: Packet,
		Addr: &net.TCPAddr{
			IP:   net.IPv4(127, 0, 0, 1),
			Port: 8080,
		},
	}
	structs.TestMsgpackEncodeDecode(t, in, true)
}
