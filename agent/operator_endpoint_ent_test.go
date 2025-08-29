//go:build consulent

package agent

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/raft"
	autopilot "github.com/hashicorp/raft-autopilot"
	autopilotent "github.com/hashicorp/raft-autopilot-enterprise"
	"github.com/stretchr/testify/require"
)

func TestAutopilotEntStateToAPIConversion(t *testing.T) {
	// this tests shows a representative state when autopilot zones are in use in combination
	// with an automated upgrade that is getting ready to promote some servers. It is big but
	// then so is the autopilot state and the resulting response from the HTTP endpoint.

	var leaderID raft.ServerID = "79324811-9588-4311-b208-f272e38aaabf"
	var zone1OldFollowerID raft.ServerID = "6ca5a41c-6162-41c1-b4eb-09082efe206f"
	var zone1NewFollowerID1 raft.ServerID = "de95799e-15a4-4c86-b508-78840554b7cb"
	var zone1NewFollowerID2 raft.ServerID = "3044d109-f028-4489-b59c-f267afe408f2"

	var zone2VoterID raft.ServerID = "6e8a37e5-a1c4-4212-a75e-91487d8cda6d"
	var zone2OldFollowerID raft.ServerID = "1baeb453-ad9e-489a-bbfe-53bee097aec8"
	var zone2NewFollowerID1 raft.ServerID = "997b0851-37c5-4d65-a477-a8b3a56eea42"
	var zone2NewFollowerID2 raft.ServerID = "4691e516-6989-4a16-8f55-12ff2226a3c9"

	var zone3VoterID raft.ServerID = "4c42fe86-321d-4e8f-be0d-c261e6cfc453"
	var zone3OldFollowerID raft.ServerID = "746b8782-ce77-41fd-bce0-cce62cca62b4"
	var zone3NewFollowerID1 raft.ServerID = "98dfd0fd-504e-4280-8e73-6983a6af1b8c"
	var zone3NewFollowerID2 raft.ServerID = "1b8044f6-1d25-4a83-9662-acdf404341d2"

	var readReplicaID raft.ServerID = "7b02a615-ccce-4251-bda8-b89e0bd4f7c7"

	input := autopilot.State{
		Healthy:          true,
		FailureTolerance: 1,
		Leader:           leaderID,
		Voters: []raft.ServerID{
			leaderID,
			zone2VoterID,
			zone3VoterID,
		},
		Ext: &autopilotent.State{
			OptimisticFailureTolerance: 10,
			ReadReplicas: []raft.ServerID{
				readReplicaID,
			},
			RedundancyZones: map[string]*autopilotent.Zone{
				"zone1": {
					Servers: []raft.ServerID{
						leaderID,
						zone1OldFollowerID,
						zone1NewFollowerID1,
						zone1NewFollowerID2,
					},
					Voters: []raft.ServerID{
						leaderID,
					},
					FailureTolerance: 3,
				},
				"zone2": {
					Servers: []raft.ServerID{
						zone2VoterID,
						zone2OldFollowerID,
						zone2NewFollowerID1,
						zone2NewFollowerID2,
					},
					Voters: []raft.ServerID{
						zone2VoterID,
					},
					FailureTolerance: 3,
				},
				"zone3": {
					Servers: []raft.ServerID{
						zone3VoterID,
						zone3OldFollowerID,
						zone3NewFollowerID1,
						zone3NewFollowerID2,
					},
					Voters: []raft.ServerID{
						zone3VoterID,
					},
					FailureTolerance: 3,
				},
			},
			Upgrade: autopilotent.UpgradeInfo{
				Status:        autopilotent.UpgradePromoting,
				TargetVersion: "2.0.0",
				Target: autopilotent.VersionList{
					NonVoters: []raft.ServerID{
						zone1NewFollowerID1,
						zone1NewFollowerID2,
						zone2NewFollowerID1,
						zone2NewFollowerID2,
						zone3NewFollowerID1,
						zone3NewFollowerID2,
					},
				},
				Other: autopilotent.VersionList{
					Voters: []raft.ServerID{
						leaderID,
						zone2VoterID,
						zone3VoterID,
					},
					NonVoters: []raft.ServerID{
						zone1OldFollowerID,
						zone2OldFollowerID,
						zone3OldFollowerID,
					},
					ReadReplicas: []raft.ServerID{
						readReplicaID,
					},
				},
				RedundancyZones: map[string]*autopilotent.ZoneVersions{
					"zone1": {
						Target: autopilotent.VersionList{
							NonVoters: []raft.ServerID{
								zone1NewFollowerID1,
								zone1NewFollowerID2,
							},
						},
						Other: autopilotent.VersionList{
							Voters: []raft.ServerID{
								leaderID,
							},
							NonVoters: []raft.ServerID{
								zone1OldFollowerID,
							},
						},
					},
					"zone2": {
						Target: autopilotent.VersionList{
							NonVoters: []raft.ServerID{
								zone2NewFollowerID1,
								zone2NewFollowerID2,
							},
						},
						Other: autopilotent.VersionList{
							Voters: []raft.ServerID{
								zone2VoterID,
							},
							NonVoters: []raft.ServerID{
								zone2OldFollowerID,
							},
						},
					},
					"zone3": {
						Target: autopilotent.VersionList{
							NonVoters: []raft.ServerID{
								zone3NewFollowerID1,
								zone3NewFollowerID2,
							},
						},
						Other: autopilotent.VersionList{
							Voters: []raft.ServerID{
								zone3VoterID,
							},
							NonVoters: []raft.ServerID{
								zone3OldFollowerID,
							},
						},
					},
				},
			},
		},
		Servers: map[raft.ServerID]*autopilot.ServerState{
			leaderID: {
				Server: autopilot.Server{
					ID:         leaderID,
					Name:       "node1",
					Address:    "198.18.0.1:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"foo":     "bar",
						"zone":    "zone1",
						"upgrade": "1.0.0",
					},
					NodeType: autopilotent.NodeZoneVoter,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "1.0.0",
						RedundancyZone: "zone1",
					},
				},
				State: autopilot.RaftLeader,
				Stats: autopilot.ServerStats{
					LastContact: 0,
					LastTerm:    3,
					LastIndex:   42,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
				},
			},
			zone1OldFollowerID: {
				Server: autopilot.Server{
					ID:         zone1OldFollowerID,
					Name:       "node2",
					Address:    "198.18.0.2:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"bar":     "baz",
						"zone":    "zone1",
						"upgrade": "1.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "1.0.0",
						RedundancyZone: "zone1",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   41,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
				},
			},
			zone1NewFollowerID1: {
				Server: autopilot.Server{
					ID:         zone1NewFollowerID1,
					Name:       "node1.new",
					Address:    "198.18.1.1:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"foo":     "bar",
						"zone":    "zone1",
						"upgrade": "2.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "2.0.0",
						RedundancyZone: "zone1",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: 0,
					LastTerm:    3,
					LastIndex:   42,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
				},
			},
			zone1NewFollowerID2: {
				Server: autopilot.Server{
					ID:         zone1NewFollowerID2,
					Name:       "node2.new",
					Address:    "198.18.1.2:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"bar":     "baz",
						"zone":    "zone1",
						"upgrade": "2.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "2.0.0",
						RedundancyZone: "zone1",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   41,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
				},
			},

			zone2VoterID: {
				Server: autopilot.Server{
					ID:         zone2VoterID,
					Name:       "node3",
					Address:    "198.18.0.3:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"foo":     "bar",
						"zone":    "zone2",
						"upgrade": "1.0.0",
					},
					NodeType: autopilotent.NodeZoneVoter,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "1.0.0",
						RedundancyZone: "zone2",
					},
				},
				State: autopilot.RaftVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   42,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
				},
			},
			zone2OldFollowerID: {
				Server: autopilot.Server{
					ID:         zone2OldFollowerID,
					Name:       "node4",
					Address:    "198.18.0.4:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"bar":     "baz",
						"zone":    "zone2",
						"upgrade": "1.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "1.0.0",
						RedundancyZone: "zone2",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   41,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
				},
			},
			zone2NewFollowerID1: {
				Server: autopilot.Server{
					ID:         zone2NewFollowerID1,
					Name:       "node3.new",
					Address:    "198.18.1.3:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"foo":     "bar",
						"zone":    "zone2",
						"upgrade": "2.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "2.0.0",
						RedundancyZone: "zone2",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   42,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
				},
			},
			zone2NewFollowerID2: {
				Server: autopilot.Server{
					ID:         zone2NewFollowerID2,
					Name:       "node4.new",
					Address:    "198.18.1.4:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"bar":     "baz",
						"zone":    "zone2",
						"upgrade": "2.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "2.0.0",
						RedundancyZone: "zone2",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   41,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
				},
			},

			zone3VoterID: {
				Server: autopilot.Server{
					ID:         zone3VoterID,
					Name:       "node5",
					Address:    "198.18.0.5:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"foo":     "bar",
						"zone":    "zone3",
						"upgrade": "1.0.0",
					},
					NodeType: autopilotent.NodeZoneVoter,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "1.0.0",
						RedundancyZone: "zone3",
					},
				},
				State: autopilot.RaftVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   42,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
				},
			},
			zone3OldFollowerID: {
				Server: autopilot.Server{
					ID:         zone3OldFollowerID,
					Name:       "node6",
					Address:    "198.18.0.6:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"bar":     "baz",
						"zone":    "zone3",
						"upgrade": "1.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "1.0.0",
						RedundancyZone: "zone3",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   41,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
				},
			},
			zone3NewFollowerID1: {
				Server: autopilot.Server{
					ID:         zone3NewFollowerID1,
					Name:       "node5.new",
					Address:    "198.18.1.5:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"foo":     "bar",
						"zone":    "zone3",
						"upgrade": "2.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "2.0.0",
						RedundancyZone: "zone3",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   42,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
				},
			},
			zone3NewFollowerID2: {
				Server: autopilot.Server{
					ID:         zone3NewFollowerID2,
					Name:       "node6.new",
					Address:    "198.18.1.6:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"bar":     "baz",
						"zone":    "zone3",
						"upgrade": "2.0.0",
					},
					NodeType: autopilotent.NodeZoneStandby,
					Ext: &autopilotent.Server{
						ReadReplica:    false,
						UpgradeVersion: "2.0.0",
						RedundancyZone: "zone3",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: time.Millisecond,
					LastTerm:    3,
					LastIndex:   41,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
				},
			},

			readReplicaID: {
				Server: autopilot.Server{
					ID:         readReplicaID,
					Name:       "read-replica",
					Address:    "198.18.0.7:8300",
					NodeStatus: autopilot.NodeAlive,
					Version:    "1.9.0",
					Meta: map[string]string{
						"baz":     "foo",
						"version": "1.0.0",
					},
					NodeType: autopilotent.NodeReadReplica,
					Ext: &autopilotent.Server{
						ReadReplica:    true,
						UpgradeVersion: "1.0.0",
					},
				},
				State: autopilot.RaftNonVoter,
				Stats: autopilot.ServerStats{
					LastContact: 2 * time.Millisecond,
					LastTerm:    3,
					LastIndex:   39,
				},
				Health: autopilot.ServerHealth{
					Healthy:     true,
					StableSince: time.Date(2020, 11, 6, 14, 53, 0, 0, time.UTC),
				},
			},
		},
	}

	expected := api.AutopilotState{
		Healthy:          true,
		FailureTolerance: 1,
		Leader:           string(leaderID),
		Voters: []string{
			string(leaderID),
			string(zone2VoterID),
			string(zone3VoterID),
		},
		OptimisticFailureTolerance: 10,
		ReadReplicas: []string{
			string(readReplicaID),
		},
		RedundancyZones: map[string]api.AutopilotZone{
			"zone1": {
				Servers: []string{
					string(leaderID),
					string(zone1OldFollowerID),
					string(zone1NewFollowerID1),
					string(zone1NewFollowerID2),
				},
				Voters: []string{
					string(leaderID),
				},
				FailureTolerance: 3,
			},
			"zone2": {
				Servers: []string{
					string(zone2VoterID),
					string(zone2OldFollowerID),
					string(zone2NewFollowerID1),
					string(zone2NewFollowerID2),
				},
				Voters: []string{
					string(zone2VoterID),
				},
				FailureTolerance: 3,
			},
			"zone3": {
				Servers: []string{
					string(zone3VoterID),
					string(zone3OldFollowerID),
					string(zone3NewFollowerID1),
					string(zone3NewFollowerID2),
				},
				Voters: []string{
					string(zone3VoterID),
				},
				FailureTolerance: 3,
			},
		},
		Upgrade: &api.AutopilotUpgrade{
			Status:        api.AutopilotUpgradePromoting,
			TargetVersion: "2.0.0",
			TargetVersionNonVoters: []string{
				string(zone1NewFollowerID1),
				string(zone1NewFollowerID2),
				string(zone2NewFollowerID1),
				string(zone2NewFollowerID2),
				string(zone3NewFollowerID1),
				string(zone3NewFollowerID2),
			},
			OtherVersionVoters: []string{
				string(leaderID),
				string(zone2VoterID),
				string(zone3VoterID),
			},
			OtherVersionNonVoters: []string{
				string(zone1OldFollowerID),
				string(zone2OldFollowerID),
				string(zone3OldFollowerID),
			},
			OtherVersionReadReplicas: []string{
				string(readReplicaID),
			},
			RedundancyZones: map[string]api.AutopilotZoneUpgradeVersions{
				"zone1": {
					TargetVersionNonVoters: []string{
						string(zone1NewFollowerID1),
						string(zone1NewFollowerID2),
					},
					OtherVersionVoters: []string{
						string(leaderID),
					},
					OtherVersionNonVoters: []string{
						string(zone1OldFollowerID),
					},
				},
				"zone2": {
					TargetVersionNonVoters: []string{
						string(zone2NewFollowerID1),
						string(zone2NewFollowerID2),
					},
					OtherVersionVoters: []string{
						string(zone2VoterID),
					},
					OtherVersionNonVoters: []string{
						string(zone2OldFollowerID),
					},
				},
				"zone3": {
					TargetVersionNonVoters: []string{
						string(zone3NewFollowerID1),
						string(zone3NewFollowerID2),
					},
					OtherVersionVoters: []string{
						string(zone3VoterID),
					},
					OtherVersionNonVoters: []string{
						string(zone3OldFollowerID),
					},
				},
			},
		},
		Servers: map[string]api.AutopilotServer{
			string(leaderID): {
				ID:         string(leaderID),
				Name:       "node1",
				Address:    "198.18.0.1:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"foo":     "bar",
					"zone":    "zone1",
					"upgrade": "1.0.0",
				},
				NodeType:       api.AutopilotTypeZoneVoter,
				ReadReplica:    false,
				UpgradeVersion: "1.0.0",
				RedundancyZone: "zone1",
				Status:         api.AutopilotServerLeader,
				LastContact:    api.NewReadableDuration(0),
				LastTerm:       3,
				LastIndex:      42,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
			},
			string(zone1OldFollowerID): {
				ID:         string(zone1OldFollowerID),
				Name:       "node2",
				Address:    "198.18.0.2:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"bar":     "baz",
					"zone":    "zone1",
					"upgrade": "1.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "1.0.0",
				RedundancyZone: "zone1",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      41,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
			},
			string(zone1NewFollowerID1): {
				ID:         string(zone1NewFollowerID1),
				Name:       "node1.new",
				Address:    "198.18.1.1:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"foo":     "bar",
					"zone":    "zone1",
					"upgrade": "2.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "2.0.0",
				RedundancyZone: "zone1",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(0),
				LastTerm:       3,
				LastIndex:      42,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
			},
			string(zone1NewFollowerID2): {
				ID:         string(zone1NewFollowerID2),
				Name:       "node2.new",
				Address:    "198.18.1.2:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"bar":     "baz",
					"zone":    "zone1",
					"upgrade": "2.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "2.0.0",
				RedundancyZone: "zone1",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      41,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
			},

			string(zone2VoterID): {
				ID:         string(zone2VoterID),
				Name:       "node3",
				Address:    "198.18.0.3:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"foo":     "bar",
					"zone":    "zone2",
					"upgrade": "1.0.0",
				},
				NodeType:       api.AutopilotTypeZoneVoter,
				ReadReplica:    false,
				UpgradeVersion: "1.0.0",
				RedundancyZone: "zone2",
				Status:         api.AutopilotServerVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      42,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
			},
			string(zone2OldFollowerID): {
				ID:         string(zone2OldFollowerID),
				Name:       "node4",
				Address:    "198.18.0.4:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"bar":     "baz",
					"zone":    "zone2",
					"upgrade": "1.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "1.0.0",
				RedundancyZone: "zone2",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      41,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
			},
			string(zone2NewFollowerID1): {
				ID:         string(zone2NewFollowerID1),
				Name:       "node3.new",
				Address:    "198.18.1.3:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"foo":     "bar",
					"zone":    "zone2",
					"upgrade": "2.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "2.0.0",
				RedundancyZone: "zone2",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      42,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
			},
			string(zone2NewFollowerID2): {
				ID:         string(zone2NewFollowerID2),
				Name:       "node4.new",
				Address:    "198.18.1.4:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"bar":     "baz",
					"zone":    "zone2",
					"upgrade": "2.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "2.0.0",
				RedundancyZone: "zone2",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      41,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
			},

			string(zone3VoterID): {
				ID:         string(zone3VoterID),
				Name:       "node5",
				Address:    "198.18.0.5:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"foo":     "bar",
					"zone":    "zone3",
					"upgrade": "1.0.0",
				},
				NodeType:       api.AutopilotTypeZoneVoter,
				ReadReplica:    false,
				UpgradeVersion: "1.0.0",
				RedundancyZone: "zone3",
				Status:         api.AutopilotServerVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      42,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
			},
			string(zone3OldFollowerID): {
				ID:         string(zone3OldFollowerID),
				Name:       "node6",
				Address:    "198.18.0.6:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"bar":     "baz",
					"zone":    "zone3",
					"upgrade": "1.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "1.0.0",
				RedundancyZone: "zone3",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      41,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
			},
			string(zone3NewFollowerID1): {
				ID:         string(zone3NewFollowerID1),
				Name:       "node5.new",
				Address:    "198.18.1.5:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"foo":     "bar",
					"zone":    "zone3",
					"upgrade": "2.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "2.0.0",
				RedundancyZone: "zone3",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      42,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 51, 0, 0, time.UTC),
			},
			string(zone3NewFollowerID2): {
				ID:         string(zone3NewFollowerID2),
				Name:       "node6.new",
				Address:    "198.18.1.6:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"bar":     "baz",
					"zone":    "zone3",
					"upgrade": "2.0.0",
				},
				NodeType:       api.AutopilotTypeZoneStandby,
				ReadReplica:    false,
				UpgradeVersion: "2.0.0",
				RedundancyZone: "zone3",
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(time.Millisecond),
				LastTerm:       3,
				LastIndex:      41,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 52, 0, 0, time.UTC),
			},

			string(readReplicaID): {
				ID:         string(readReplicaID),
				Name:       "read-replica",
				Address:    "198.18.0.7:8300",
				NodeStatus: "alive",
				Version:    "1.9.0",
				Meta: map[string]string{
					"baz":     "foo",
					"version": "1.0.0",
				},
				ReadReplica:    true,
				UpgradeVersion: "1.0.0",
				NodeType:       api.AutopilotTypeReadReplica,
				Status:         api.AutopilotServerNonVoter,
				LastContact:    api.NewReadableDuration(2 * time.Millisecond),
				LastTerm:       3,
				LastIndex:      39,
				Healthy:        true,
				StableSince:    time.Date(2020, 11, 6, 14, 53, 0, 0, time.UTC),
			},
		},
	}

	require.Equal(t, &expected, autopilotToAPIState(&input))
}

func TestOperator_Usage_Enterprise(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)

	t.Parallel()
	a := NewTestAgent(t, "")
	defer a.Shutdown()

	setupEnterpriseCatalogData(t, a, "", "dc1")

	newTestRequest := func(t *testing.T, path string) (*http.Request, *httptest.ResponseRecorder) {
		req, err := http.NewRequest("GET", path, nil)
		require.NoError(t, err)
		return req, httptest.NewRecorder()
	}

	req, resp := newTestRequest(t, "/v1/operator/usage")

	// Add connect-native service to check that we include it in the billable service instances
	require.NoError(t, upsertTestService(a.RPC, "", "dc1", "connect-native-app", "test-node", "", func(svc *structs.NodeService) {
		svc.Connect.Native = true
	}))

	raw, err := a.srv.OperatorUsage(resp, req)
	require.NoError(t, err)

	expected := map[string]structs.ServiceUsage{
		"dc1": {
			Services:         10,
			ServiceInstances: 10,
			ConnectServiceInstances: map[string]int{
				"api-gateway":         0,
				"connect-native":      1,
				"connect-proxy":       1,
				"ingress-gateway":     0,
				"mesh-gateway":        0,
				"terminating-gateway": 0,
			},
			// 8 = 10 total service instances - 1 connect proxy - 1 consul service
			BillableServiceInstances: 8,
			Nodes:                    4,
			EnterpriseServiceUsage: structs.EnterpriseServiceUsage{
				PartitionNamespaceServices: map[string]map[string]int{
					"a": {
						"bar":     1,
						"default": 0,
						"foo":     2,
					},
					"b": {
						"bar-b":   0,
						"default": 0,
						"foo":     1,
					},
					"default": {
						"bar":     1,
						"default": 2,
						"foo":     3,
					},
				},
				PartitionNamespaceServiceInstances: map[string]map[string]int{
					"a": {
						"bar":     1,
						"default": 0,
						"foo":     2,
					},
					"b": {
						"bar-b":   0,
						"default": 0,
						"foo":     1,
					},
					"default": {
						"bar":     1,
						"default": 2,
						"foo":     3,
					},
				},
				PartitionNamespaceBillableServiceInstances: map[string]map[string]int{
					"a": {
						"bar":     1,
						"default": 0,
						"foo":     2,
					},
					"b": {
						"bar-b":   0,
						"default": 0,
						"foo":     1,
					},
					"default": {
						"bar":     1,
						"default": 1,
						"foo":     2,
					},
				},
				PartitionNamespaceConnectServiceInstances: map[string]map[string]map[string]int{
					"a": {
						"bar": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
						"default": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
						"foo": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
					},
					"b": {
						"bar-b": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
						"default": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
						"foo": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
					},

					"default": {
						"bar": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
						"default": {
							"api-gateway":         0,
							"connect-native":      1,
							"connect-proxy":       0,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
						"foo": {
							"api-gateway":         0,
							"connect-native":      0,
							"connect-proxy":       1,
							"ingress-gateway":     0,
							"mesh-gateway":        0,
							"terminating-gateway": 0,
						},
					},
				},
			},
		},
	}
	require.Equal(t, expected, raw.(structs.Usage).Usage)
}
