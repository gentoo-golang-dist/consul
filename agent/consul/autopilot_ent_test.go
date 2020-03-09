// +build consulent

package consul

import (
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/consul/autopilot"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	msgpackrpc "github.com/hashicorp/net-rpc-msgpackrpc"
	"github.com/hashicorp/raft"
)

func TestAdvancedAutopilot_DesignateNonVoter(t *testing.T) {
	maybeSkipEntTest(t)
	conf := func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.BootstrapExpect = 2
		c.RaftConfig.ProtocolVersion = 3
	}
	dir1, s1 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	dir2, s2 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.NonVoter = true
		c.RaftConfig.ProtocolVersion = 3
	})
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	joinLAN(t, s2, s1)
	joinLAN(t, s3, s1)
	retry.Run(t, func(r *retry.R) { r.Check(wantRaft([]*Server{s1, s2, s3})) })

	// Wait twice the server stabilization threshold to give the server
	// time to be promoted
	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	time.Sleep(2 * s1.config.AutopilotConfig.ServerStabilizationTime)

	future := s1.raft.GetConfiguration()
	if err := future.Error(); err != nil {
		t.Fatalf("err: %s", err)
	}

	nonVoters := 0
	for _, s := range future.Configuration().Servers {
		if !autopilot.IsPotentialVoter(s.Suffrage) {
			nonVoters++
		}
	}

	if nonVoters != 1 {
		t.Fatalf("bad: %v", future.Configuration().Servers)
	}
}

func TestAdvancedAutopilot_RedundancyZone(t *testing.T) {
	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = true
		c.RaftConfig.ProtocolVersion = 3
		c.AutopilotConfig.RedundancyZoneTag = "az"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	conf := func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.RaftConfig.ProtocolVersion = 3
	}
	dir2, s2 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	dir4, s4 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir4)
	defer s4.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	setAZ := func(az string, server *Server) {
		state := s1.fsm.State()
		node := &structs.Node{
			ID:   server.config.NodeID,
			Node: server.config.NodeName,
			Meta: map[string]string{
				"az": az,
			},
		}
		if err := state.EnsureNode(0, node); err != nil {
			t.Fatal(err)
		}
	}
	setAZ("east", s1)
	setAZ("west", s2)
	setAZ("west-2", s3)
	setAZ("west-2", s4)

	joinLAN(t, s2, s1)
	joinLAN(t, s3, s1)
	retry.Run(t, func(r *retry.R) { r.Check(wantRaft([]*Server{s1, s2, s3})) })

	// Wait past the stabilization time to give the servers a chance to be promoted
	time.Sleep(2*s1.config.AutopilotConfig.ServerStabilizationTime + s1.config.AutopilotInterval)

	// Now s2 and s3 should be voters
	{
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			t.Fatal(err)
		}
		servers := future.Configuration().Servers
		if len(servers) != 3 {
			t.Fatalf("bad: %v", servers)
		}
		// s2 and s3 should be voters now
		if servers[1].Suffrage != raft.Voter && servers[2].Suffrage != raft.Voter {
			t.Fatalf("bad: %v", servers)
		}
	}

	// Join s4
	joinLAN(t, s4, s1)
	time.Sleep(2*s1.config.AutopilotConfig.ServerStabilizationTime + s1.config.AutopilotInterval)

	// s4 should not be a voter yet
	{
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			t.Fatal(err)
		}
		servers := future.Configuration().Servers
		if servers[3].Suffrage == raft.Voter {
			t.Fatalf("bad: %v", servers)
		}
	}

	s3.Shutdown()

	// s4 should be a voter now, s3 should be removed
	retry.Run(t, func(r *retry.R) {
		r.Check(wantRaft([]*Server{s1, s2, s4}))
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		servers := future.Configuration().Servers
		for _, s := range servers {
			if s.Suffrage != raft.Voter {
				r.Fatalf("bad: %v", servers)
			}
		}
	})
}

func TestAdvancedAutopilot_DemoteRedundantZoneVoters(t *testing.T) {
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = true
		c.RaftConfig.ProtocolVersion = 3
		c.AutopilotConfig.RedundancyZoneTag = ""
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	conf := func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.RaftConfig.ProtocolVersion = 3
	}
	dir2, s2 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	dir4, s4 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir4)
	defer s4.Shutdown()

	dir5, s5 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir5)
	defer s5.Shutdown()

	dir6, s6 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir6)
	defer s6.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	setAZ := func(az string, server *Server) {
		state := s1.fsm.State()
		node := &structs.Node{
			ID:   server.config.NodeID,
			Node: server.config.NodeName,
			Meta: map[string]string{
				"az": az,
			},
		}
		if err := state.EnsureNode(0, node); err != nil {
			t.Fatal(err)
		}
	}
	setAZ("a1", s1)
	setAZ("a1", s2)
	setAZ("a2", s3)
	setAZ("a2", s4)
	setAZ("a3", s5)
	setAZ("a3", s6)

	for _, s := range []*Server{s2, s3, s4, s5, s6} {
		joinLAN(t, s, s1)
	}
	retry.Run(t, func(r *retry.R) { r.Check(wantRaft([]*Server{s1, s2, s3, s4, s5, s6})) })

	// Wait past the stabilization time to give the servers a chance to be promoted
	time.Sleep(2*s1.config.AutopilotConfig.ServerStabilizationTime + s1.config.AutopilotInterval)

	// All servers should be voters
	{
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			t.Fatal(err)
		}
		servers := future.Configuration().Servers
		if len(servers) != 6 {
			t.Fatalf("bad: %v", servers)
		}
		for i, s := range servers {
			if s.Suffrage != raft.Voter {
				t.Fatalf("server %d is not voter: %v", i, s)
			}
		}
	}

	// Configure a redundancy zone.
	var reply *bool
	newConf := *s1.config.AutopilotConfig
	newConf.RedundancyZoneTag = "az"
	args := &structs.AutopilotSetConfigRequest{
		Datacenter: "dc1",
		Config:     newConf,
	}
	if err := msgpackrpc.CallWithCodec(codec, "Operator.AutopilotSetConfiguration", &args, &reply); err != nil {
		t.Fatalf("err: %v", err)
	}

	time.Sleep(2*s1.config.AutopilotConfig.ServerStabilizationTime + s1.config.AutopilotInterval)

	// Now we should have one voter per zone.
	desiredVoters := map[raft.ServerID]bool{
		s1.config.RaftConfig.LocalID: true,
		s3.config.RaftConfig.LocalID: true,
		s5.config.RaftConfig.LocalID: true,
	}
	retry.Run(t, func(r *retry.R) {
		r.Check(wantRaft([]*Server{s1, s2, s3, s4, s5, s6}))
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		servers := future.Configuration().Servers
		for _, s := range servers {
			if desiredVoters[s.ID] {
				if s.Suffrage != raft.Voter {
					r.Fatalf("server %q should be voter: %v", s.ID, servers)
				}
			} else if s.Suffrage != raft.Nonvoter {
				r.Fatalf("server %q should be nonvoter: %v", s.ID, servers)
			}
		}
	})
}

func TestAdvancedAutopilot_UpgradeMigration(t *testing.T) {
	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = true
		c.RaftConfig.ProtocolVersion = 3
		c.Build = "0.8.0"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.RaftConfig.ProtocolVersion = 3
		c.Build = "0.8.1"
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	joinLAN(t, s2, s1)

	// Wait for the migration to complete
	retry.Run(t, func(r *retry.R) {
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		for _, s := range future.Configuration().Servers {
			switch s.ID {
			case raft.ServerID(s1.config.NodeID):
				if got, want := s.Suffrage, raft.Nonvoter; got != want {
					r.Fatalf("got %v want %v", got, want)
				}

			case raft.ServerID(s2.config.NodeID):
				if got, want := s.Suffrage, raft.Voter; got != want {
					r.Fatalf("got %v want %v", got, want)
				}

			default:
				r.Fatalf("unexpected server %s", s.ID)
			}
		}

		if !s2.IsLeader() {
			r.Fatal("server 2 should be the leader")
		}
	})
}

func TestAdvancedAutopilot_RedundancyZone_FailedZone(t *testing.T) {
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = true
		c.RaftConfig.ProtocolVersion = 3
		c.AutopilotConfig.RedundancyZoneTag = "az"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	conf := func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.RaftConfig.ProtocolVersion = 3
	}
	dir2, s2 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	dir4, s4 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir4)
	defer s4.Shutdown()

	dir5, s5 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir5)
	defer s5.Shutdown()

	dir6, s6 := testServerWithConfig(t, conf)
	defer os.RemoveAll(dir6)
	defer s6.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	setAZ := func(az string, server *Server) {
		state := s1.fsm.State()
		node := &structs.Node{
			ID:   server.config.NodeID,
			Node: server.config.NodeName,
			Meta: map[string]string{
				"az": az,
			},
		}
		if err := state.EnsureNode(0, node); err != nil {
			t.Fatal(err)
		}
	}
	setAZ("a", s1)
	setAZ("a", s2)
	setAZ("b", s3)
	setAZ("b", s4)
	setAZ("c", s5)
	setAZ("c", s6)

	joinLAN(t, s3, s1)
	joinLAN(t, s5, s1)
	retry.Run(t, func(r *retry.R) { r.Check(wantRaft([]*Server{s1, s3, s5})) })

	// Wait past the stabilization time to give the servers a chance to be promoted
	// Now s3 and s5 should be voters
	retry.Run(t, func(r *retry.R) {
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		servers := future.Configuration().Servers
		if len(servers) != 3 {
			r.Fatalf("bad: %v", servers)
		}
		// s3 and s5 should be voters now
		if servers[1].Suffrage != raft.Voter && servers[2].Suffrage != raft.Voter {
			r.Fatalf("bad: %v", servers)
		}
	})

	// Join s2, s4 and s6
	joinLAN(t, s2, s1)
	joinLAN(t, s4, s1)
	joinLAN(t, s6, s1)

	// New servers should not be voters yet
	var servers []raft.Server
	retry.Run(t, func(r *retry.R) {
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		servers = future.Configuration().Servers
		if len(servers) < 6 {
			r.Fatalf("bad server count: %v", servers)
		}
	})
	if servers[3].Suffrage == raft.Voter ||
		servers[4].Suffrage == raft.Voter ||
		servers[5].Suffrage == raft.Voter {
		t.Fatalf("bad: %v", servers)
	}

	// Remove s5.
	s6.Shutdown()
	retry.Run(t, func(r *retry.R) {
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		servers := future.Configuration().Servers
		if len(servers) != 5 {
			r.Fatalf("bad server count: %v", servers)
		}
	})

	// Shut down the last server in zone c.
	s5.Shutdown()

	// s1 and s3 should still be the only voters
	retry.Run(t, func(r *retry.R) {
		r.Check(wantRaft([]*Server{s1, s2, s3, s4}))
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		servers := future.Configuration().Servers
		for i, s := range servers {
			if s.Suffrage != raft.Voter && i < 2 {
				r.Fatalf("bad: %v", servers)
			} else if s.Suffrage == raft.Voter && i >= 2 {
				r.Fatalf("bad: %v", servers)
			}
		}
	})
}

func TestAdvancedAutopilot_CustomUpgradeMigration(t *testing.T) {
	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = true
		c.RaftConfig.ProtocolVersion = 3
		c.AutopilotConfig.UpgradeVersionTag = "build"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.RaftConfig.ProtocolVersion = 3
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	joinLAN(t, s2, s1)

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	testrpc.WaitForLeader(t, s2.RPC, "dc1")

	setVersion := func(version string, server *Server) {
		state := s1.fsm.State()
		node := &structs.Node{
			ID:   server.config.NodeID,
			Node: server.config.NodeName,
			Meta: map[string]string{
				"build": version,
			},
		}
		if err := state.EnsureNode(0, node); err != nil {
			t.Fatal(err)
		}
	}
	setVersion("0.0.1", s1)
	setVersion("0.0.2", s2)

	// Wait for the migration to complete
	retry.Run(t, func(r *retry.R) {
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		for _, s := range future.Configuration().Servers {
			switch s.ID {
			case raft.ServerID(s1.config.NodeID):
				if got, want := s.Suffrage, raft.Nonvoter; got != want {
					r.Fatalf("got %v want %v", got, want)
				}

			case raft.ServerID(s2.config.NodeID):
				if got, want := s.Suffrage, raft.Voter; got != want {
					r.Fatalf("got %v want %v", got, want)
				}

			default:
				r.Fatalf("unexpected server %s", s.ID)
			}
		}

		if !s2.IsLeader() {
			r.Fatal("server 2 should be the leader")
		}
	})
}

func TestAdvancedAutopilot_DisableUpgradeMigration(t *testing.T) {
	maybeSkipEntTest(t)
	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = true
		c.RaftConfig.ProtocolVersion = 3
		c.AutopilotConfig.DisableUpgradeMigration = true
		c.Build = "0.8.0"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()
	codec := rpcClient(t, s1)
	defer codec.Close()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")

	dir2, s2 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.RaftConfig.ProtocolVersion = 3
		c.Build = "0.8.0"
	})
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerWithConfig(t, func(c *Config) {
		c.Datacenter = "dc1"
		c.Bootstrap = false
		c.RaftConfig.ProtocolVersion = 3
		c.Build = "0.8.1"
	})
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	joinLAN(t, s2, s1)
	joinLAN(t, s3, s1)

	// Wait for both servers to be added as voters
	retry.Run(t, func(r *retry.R) {
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}

		for _, s := range future.Configuration().Servers {
			if got, want := s.Suffrage, raft.Voter; got != want {
				r.Fatalf("got %v want %v", got, want)
			}
		}

		if !s1.IsLeader() {
			r.Fatal("server 1 should be leader")
		}
	})
}
