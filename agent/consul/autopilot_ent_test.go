package consul

import (
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/consul/autopilot"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/testutil/retry"
	"github.com/hashicorp/raft"
)

func TestAdvancedAutopilot_DesignateNonVoter(t *testing.T) {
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
	setAZ("west", s5)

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

	// Join s4 and s5
	joinLAN(t, s4, s1)
	joinLAN(t, s5, s1)
	time.Sleep(2*s1.config.AutopilotConfig.ServerStabilizationTime + s1.config.AutopilotInterval)

	// s4 and s5 should not be voters yet
	{
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			t.Fatal(err)
		}
		servers := future.Configuration().Servers
		if servers[3].Suffrage == raft.Voter || servers[4].Suffrage == raft.Voter {
			t.Fatalf("bad: %v", servers)
		}
	}

	s3.Shutdown()
	time.Sleep(10 * time.Second)

	// s4 should be a voter now, s3 should be removed
	retry.Run(t, func(r *retry.R) {
		r.Check(wantRaft([]*Server{s1, s2, s4, s5}))
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			r.Fatal(err)
		}
		servers := future.Configuration().Servers
		if len(servers) != 4 {
			r.Fatalf("bad: %v", servers)
		}
		for _, s := range servers {
			switch s.ID {
			case s5.config.RaftConfig.LocalID:
				if s.Suffrage != raft.Nonvoter {
					r.Fatalf("s5 should not be voter: %v", servers)
				}
			default:
				if s.Suffrage != raft.Voter {
					r.Fatalf("s1, s2, s4 should be voters: %v", servers)
				}
			}
		}
	})
}

func TestAdvancedAutopilot_UpgradeMigration(t *testing.T) {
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

func TestAdvancedAutopilot_CustomUpgradeMigration(t *testing.T) {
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
