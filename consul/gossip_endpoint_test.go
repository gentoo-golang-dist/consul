package consul

import (
	"fmt"
	"net"
	"os"
	"testing"
	"time"
)

func TestGossipEndpoint_GossipDialer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer ln.Close()

	errCh := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			errCh <- err
			return
		}
		defer conn.Close()

		buf := make([]byte, 16)
		n, err := conn.Read(buf)
		if err != nil {
			errCh <- err
			return
		}

		// Make sure this sent the mode byte when it did the dial.
		if n != 1 || buf[0] != byte(rpcGossip) {
			errCh <- fmt.Errorf("bad: %#v", buf)
		}
		errCh <- nil
	}()

	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dialer := &GossipDialer{s1.connPool}
	conn, err := dialer.DialTimeout("dc1", ln.Addr().String(), 1*time.Second)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer conn.Close()

	if err := <-errCh; err != nil {
		t.Fatalf("server err: %v", err)
	}
}
