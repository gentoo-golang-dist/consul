// +build consulent

package autopilot_ent

import (
	"testing"

	"github.com/hashicorp/go-version"
	"github.com/hashicorp/raft"
)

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
