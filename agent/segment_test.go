// +build ent

package agent

import (
	"reflect"
	"strings"
	"testing"

	"fmt"

	"github.com/hashicorp/consul/test/porter"
	"github.com/pascaldekloe/goe/verify"
)

func TestSegment_DecodeConfig(t *testing.T) {
	tests := []struct {
		desc string
		in   string
		c    *Config
		err  error
	}{
		{
			in: `{"segment":"thing"}`,
			c:  &Config{Segment: "thing"},
		},
		{
			in: `{"segments":[{"name": "alpha", "bind": "127.0.0.1", "port": 1234, "rpc_listener": true, "advertise": "1.1.1.1"}]}`,
			c: &Config{Segments: []NetworkSegment{{
				Name:        "alpha",
				Bind:        "127.0.0.1",
				Port:        1234,
				RPCListener: true,
				Advertise:   "1.1.1.1",
			}}},
		},
	}

	for _, tt := range tests {
		desc := tt.desc
		if desc == "" {
			desc = tt.in
		}
		t.Run(desc, func(t *testing.T) {
			c, err := DecodeConfig(strings.NewReader(tt.in))
			if got, want := err, tt.err; !reflect.DeepEqual(got, want) {
				t.Fatalf("got error %v want %v", got, want)
			}
			got, want := c, tt.c
			verify.Values(t, "", got, want)
		})
	}
}

func TestSegment_Validate(t *testing.T) {
	t.Parallel()
	tooManySegments := &Config{Server: true}
	for i := 0; i < SegmentLimit+1; i++ {
		tooManySegments.Segments = append(tooManySegments.Segments, NetworkSegment{})
	}
	if err := ValidateSegments(tooManySegments); !strings.Contains(err.Error(), "Cannot exceed network segment limit") {
		t.Fatalf("bad: %v", err)
	}

	if err := ValidateSegments(&Config{
		Segments: []NetworkSegment{{Name: ""}},
		Server:   true,
	}); !strings.Contains(err.Error(), "Segment name cannot be blank") {
		t.Fatalf("bad: %v", err)
	}

	segmentNameTooLong := &Config{
		Segments: []NetworkSegment{{Name: strings.Repeat("a", SegmentNameLimit+1)}},
		Server:   true,
	}
	if err := ValidateSegments(segmentNameTooLong); !strings.Contains(err.Error(), "exceeds maximum length") {
		t.Fatalf("bad: %v", err)
	}

	duplicatePorts := &Config{
		Segments: []NetworkSegment{
			{Name: "asdf", Port: 1234},
			{Name: "qwer", Port: 1234},
		},
		Server: true,
	}
	if err := ValidateSegments(duplicatePorts); !strings.Contains(err.Error(), "port 1234 overlaps with segment \"asdf\"") {
		t.Fatalf("bad: %v", err)
	}

	duplicateNames := &Config{
		Segments: []NetworkSegment{
			{Name: "asdf", Port: 1234},
			{Name: "asdf", Port: 2345},
		},
		Server: true,
	}
	if err := ValidateSegments(duplicateNames); !strings.Contains(err.Error(), "name \"asdf\" given multiple times") {
		t.Fatalf("bad: %v", err)
	}

	missingPort := &Config{
		Segments: []NetworkSegment{
			{Name: "asdf", Port: 1234},
			{Name: "qwer"},
		},
		Server: true,
	}
	if err := ValidateSegments(missingPort); !strings.Contains(err.Error(), "Invalid port number 0, must be > 0") {
		t.Fatalf("bad: %v", err)
	}
}

func TestSegment_Keyring(t *testing.T) {
	t.Parallel()

	key := "tbLJg26ZJyJ9pK3qhc9jig=="

	// Should be no configured keyring file by default.
	t.Run("no keys", func(t *testing.T) {
		ports, err := porter.RandomPorts(1)
		if err != nil {
			panic(err)
		}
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

		a1 := &TestAgent{Name: t.Name(), HCL: hclConfig}
		a1.Start()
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
		ports, err := porter.RandomPorts(1)
		if err != nil {
			panic(err)
		}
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
		a2 := &TestAgent{Name: t.Name(), HCL: hclConfig, Key: key}
		a2.Start()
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
