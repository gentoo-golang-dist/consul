package consul

import (
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/consul/structs"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/testutil/retry"
	"github.com/hashicorp/go-version"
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
	for _, s := range []*Server{s1, s2, s3} {
		retry.Run(t, func(r *retry.R) { r.Check(wantPeers(s, 3)) })
	}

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
		if !isVoter(s.Suffrage) {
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
	defer s3.Shutdown()

	joinLAN(t, s2, s1)
	joinLAN(t, s3, s1)
	for _, s := range []*Server{s1, s2, s3} {
		retry.Run(t, func(r *retry.R) { r.Check(wantPeers(s, 3)) })
	}

	// Wait past the stabilization time to give the servers a chance to be promoted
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
	setAZ("west", s3)
	setAZ("west-2", s4)

	time.Sleep(2 * s1.config.AutopilotConfig.ServerStabilizationTime)

	// Neither server should be promoted yet
	{
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			t.Fatal(err)
		}
		servers := future.Configuration().Servers
		if len(servers) != 3 {
			t.Fatalf("bad: %v", servers)
		}
		if servers[1].Suffrage != raft.Nonvoter {
			t.Fatalf("bad: %v", servers)
		}
		if servers[2].Suffrage != raft.Nonvoter {
			t.Fatalf("bad: %v", servers)
		}
	}

	// Join the 4th server
	joinLAN(t, s4, s1)
	for _, s := range []*Server{s1, s2, s3, s4} {
		retry.Run(t, func(r *retry.R) { r.Check(wantPeers(s, 4)) })
	}

	// Wait past the stabilization time to give the servers a chance to be promoted
	time.Sleep(2 * s1.config.AutopilotConfig.ServerStabilizationTime)

	// Now s4 and one of s2/s3 should be a voter
	{
		future := s1.raft.GetConfiguration()
		if err := future.Error(); err != nil {
			t.Fatal(err)
		}
		servers := future.Configuration().Servers
		if len(servers) != 4 {
			t.Fatalf("bad: %v", servers)
		}
		// One of s2/s3 should be a voter now
		if servers[1].Suffrage != raft.Voter && servers[2].Suffrage != raft.Voter {
			t.Fatalf("bad: %v", servers)
		}
		if servers[1].Suffrage == raft.Voter && servers[2].Suffrage == raft.Voter {
			t.Fatalf("bad: %v", servers)
		}
		// s4 should be a voter now too
		if servers[3].Suffrage != raft.Voter {
			t.Fatalf("bad: %v", servers)
		}
	}
}

func TestAdvancedAutopilot_computeMigrationInfo(t *testing.T) {
	oldVersion, _ := version.NewVersion("0.7.5")
	newVersion, _ := version.NewVersion("0.8.0")
	newerVersion, _ := version.NewVersion("0.8.1")
	cases := []struct {
		servers  map[raft.ServerID]*autopilotServer
		expected migrationInfo
	}{
		// One server
		{
			servers: map[raft.ServerID]*autopilotServer{
				"server1": {
					Server:  raft.Server{Suffrage: raft.Voter},
					version: oldVersion,
				},
			},
			expected: migrationInfo{
				desiredVersion:       oldVersion,
				desiredVersionVoters: 1,
			},
		},
		// Two servers, same version
		{
			servers: map[raft.ServerID]*autopilotServer{
				"server1": {
					Server:  raft.Server{Suffrage: raft.Voter},
					version: oldVersion,
				},
				"server2": {
					Server:  raft.Server{Suffrage: raft.Nonvoter},
					version: oldVersion,
				},
			},
			expected: migrationInfo{
				desiredVersion:       oldVersion,
				desiredVersionVoters: 1,
			},
		},
		// Two servers, one with new version
		{
			servers: map[raft.ServerID]*autopilotServer{
				"server1": {
					Server:  raft.Server{Suffrage: raft.Voter},
					version: oldVersion,
				},
				"server2": {
					Server:  raft.Server{Suffrage: raft.Nonvoter},
					version: newVersion,
				},
			},
			expected: migrationInfo{
				desiredVersion:       newVersion,
				oldVoters:            1,
				desiredVersionVoters: 0,
				multipleVersions:     true,
				demotions:            []raft.Server{{ID: "server1"}},
			},
		},
		// Three servers, non-voter with new version
		{
			servers: map[raft.ServerID]*autopilotServer{
				"server1": {
					Server:  raft.Server{Suffrage: raft.Voter},
					version: oldVersion,
				},
				"server2": {
					Server:  raft.Server{Suffrage: raft.Nonvoter},
					version: oldVersion,
				},
				"server3": {
					Server:  raft.Server{Suffrage: raft.Nonvoter},
					version: newVersion,
				},
			},
			expected: migrationInfo{
				desiredVersion:       oldVersion,
				oldVoters:            0,
				desiredVersionVoters: 1,
				multipleVersions:     true,
				demotions:            []raft.Server{},
			},
		},
		// Three servers, voter with new version, should demote server3 to roll back
		{
			servers: map[raft.ServerID]*autopilotServer{
				"server1": {
					Server:  raft.Server{Suffrage: raft.Nonvoter},
					version: oldVersion,
				},
				"server2": {
					Server:  raft.Server{Suffrage: raft.Nonvoter},
					version: oldVersion,
				},
				"server3": {
					Server:  raft.Server{Suffrage: raft.Voter},
					version: newVersion,
				},
			},
			expected: migrationInfo{
				desiredVersion:       oldVersion,
				oldVoters:            1,
				desiredVersionVoters: 0,
				multipleVersions:     true,
				demotions:            []raft.Server{{ID: "server3"}},
			},
		},
		// Three servers, all different versions
		{
			servers: map[raft.ServerID]*autopilotServer{
				"server1": {
					Server:  raft.Server{Suffrage: raft.Nonvoter},
					version: oldVersion,
				},
				"server2": {
					Server:  raft.Server{Suffrage: raft.Voter},
					version: newVersion,
				},
				"server3": {
					Server:  raft.Server{Suffrage: raft.Nonvoter},
					version: newerVersion,
				},
			},
			expected: migrationInfo{
				desiredVersion:       newerVersion,
				oldVoters:            1,
				desiredVersionVoters: 0,
				multipleVersions:     true,
				demotions:            []raft.Server{{ID: "server2"}},
			},
		},
	}

	for _, tc := range cases {
		for id, server := range tc.servers {
			server.ID = raft.ServerID(id)
		}
		info := computeMigrationInfo(tc.servers)
		if !info.desiredVersion.Equal(tc.expected.desiredVersion) {
			t.Fatalf("bad: %v, %v", info, tc.expected)
		}
		if info.oldVoters != tc.expected.oldVoters {
			t.Fatalf("bad: %v, %v", info, tc.expected)
		}
		if info.desiredVersionVoters != tc.expected.desiredVersionVoters {
			t.Fatalf("bad: %v, %v", info, tc.expected)
		}
		if info.multipleVersions != tc.expected.multipleVersions {
			t.Fatalf("bad: %v, %v", info, tc.expected)
		}
		if len(info.demotions) != len(tc.expected.demotions) {
			t.Fatalf("bad: %v, %v", info, tc.expected)
		}
		for i, demotion := range info.demotions {
			if tc.expected.demotions[i].ID != demotion.ID {
				t.Fatalf("bad: %v, %v", info, tc.expected)
			}
		}
	}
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
