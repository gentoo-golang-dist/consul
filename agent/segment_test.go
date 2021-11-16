//go:build consulent
// +build consulent

package agent

import (
	"fmt"
	"testing"

	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestSegment_Keyring(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	t.Parallel()

	key := "tbLJg26ZJyJ9pK3qhc9jig=="

	// Should be no configured keyring file by default.
	t.Run("no keys", func(t *testing.T) {
		ports := freeport.MustTake(1)
		defer freeport.Return(ports)

		hclConfig := `
			bind_addr = "127.0.0.1"
			advertise_addr = "127.0.0.1"
			datacenter = "dc1"
			bootstrap = true
			server = true
			performance {
				raft_multiplier = 1
			}
			segments = [{ name = "alpha"
	                      port = ` + fmt.Sprintf("%d", ports[0]) + ` }] `

		a1 := NewTestAgent(t, hclConfig)
		defer a1.Shutdown()

		c1 := a1.consulConfig()
		if c1.SerfLANConfig.KeyringFile != "" {
			t.Fatalf("bad: %#v", c1.SerfLANConfig.KeyringFile)
		}
		if c1.SerfLANConfig.MemberlistConfig.Keyring != nil {
			t.Fatalf("keyring should not be loaded")
		}
		if c1.SerfWANConfig.KeyringFile != "" {
			t.Fatalf("bad: %#v", c1.SerfLANConfig.KeyringFile)
		}
		if c1.SerfWANConfig.MemberlistConfig.Keyring != nil {
			t.Fatalf("keyring should not be loaded")
		}
		if c1.Segments[0].SerfConfig.KeyringFile != "" {
			t.Fatalf("should never have a keyring file")
		}
		if c1.Segments[0].SerfConfig.MemberlistConfig.Keyring != nil {
			t.Fatalf("should not have a keyring")
		}
	})

	// Server should auto-load LAN and WAN keyring files, and apply the LAN
	// key to the segment.
	t.Run("server with keys", func(t *testing.T) {
		ports := freeport.MustTake(1)
		defer freeport.Return(ports)

		dataDir := testutil.TempDir(t, "keyfile")
		writeKeyRings(t, key, dataDir)

		hclConfig := `
			bind_addr = "127.0.0.1"
			advertise_addr = "127.0.0.1"
			datacenter = "dc1"
			bootstrap = true
			server = true
			performance {
				raft_multiplier = 1
			}
			segments = [{ name = "alpha"
	                      port = ` + fmt.Sprintf("%d", ports[0]) + ` }] `
		a2 := StartTestAgent(t, TestAgent{HCL: hclConfig, DataDir: dataDir})
		defer a2.Shutdown()

		c2 := a2.consulConfig()
		if c2.SerfLANConfig.KeyringFile == "" {
			t.Fatalf("should have keyring file")
		}
		if c2.SerfLANConfig.MemberlistConfig.Keyring == nil {
			t.Fatalf("keyring should be loaded")
		}
		if err := checkForKey(key, c2.SerfLANConfig.MemberlistConfig.Keyring); err != nil {
			t.Fatalf("err: %v", err)
		}
		if c2.SerfWANConfig.KeyringFile == "" {
			t.Fatalf("should have keyring file")
		}
		if c2.SerfWANConfig.MemberlistConfig.Keyring == nil {
			t.Fatalf("keyring should be loaded")
		}
		if err := checkForKey(key, c2.SerfWANConfig.MemberlistConfig.Keyring); err != nil {
			t.Fatalf("err: %v", err)
		}
		if c2.Segments[0].SerfConfig.KeyringFile != "" {
			t.Fatalf("should never have a keyring file")
		}
		if c2.Segments[0].SerfConfig.MemberlistConfig.Keyring == nil {
			t.Fatalf("keyring should be loaded")
		}
		if err := checkForKey(key, c2.Segments[0].SerfConfig.MemberlistConfig.Keyring); err != nil {
			t.Fatalf("err: %v", err)
		}
	})
}
