//go:build consulent
// +build consulent

package consul

import (
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func testLeader_LegacyIntentionMigrationHookEnterprise(t *testing.T, srv *Server, firstTime bool) {
	// Disable NS deleter
	<-srv.leaderRoutineManager.Stop(namespaceDeletionRoutineName)

	// Insert some namespaces:
	{
		respRaw, err := srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &pbnamespace.NamespaceRaftWriteRequest{
			Namespaces: []*pbnamespace.Namespace{
				{
					Name: "default",
				},
				{
					Name: "dying",
				},
				{
					Name: "real",
				},
			},
		})
		require.NoError(t, err)
		require.Nil(t, respRaw)
	}

	// And ensure that the "dying" namespace is marked as deleting, but not actually removed.
	{
		respRaw, err := srv.raftApplyProtobuf(structs.NamespaceWriteRequestType, &pbnamespace.NamespaceRaftWriteRequest{
			Namespaces: []*pbnamespace.Namespace{
				{
					Name:      "dying",
					DeletedAt: timestamppb.New(time.Now().UTC()),
				},
			},
		})
		require.NoError(t, err)
		require.Nil(t, respRaw)
	}
}

func appendLegacyIntentionsForMigrationTestEnterprise(t *testing.T, srv *Server, ixns []*structs.Intention) []*structs.Intention {
	makeIxn := func(srcNS, destNS string, discarded bool) *structs.Intention {
		ixn := &structs.Intention{
			ID:              generateUUID(),
			SourceNS:        srcNS,
			SourceName:      "web",
			DestinationNS:   destNS,
			DestinationName: "api",
			SourceType:      structs.IntentionSourceConsul,
			Action:          structs.IntentionActionAllow,
			Meta:            map[string]string{},
		}

		if srcNS == "*" {
			ixn.SourceName = "*"
		}
		if destNS == "*" {
			ixn.DestinationName = "*"
		}

		if discarded {
			ixn.Meta["unit-test-discarded"] = "1"
		}

		//nolint:staticcheck
		ixn.UpdatePrecedence()
		//nolint:staticcheck
		ixn.SetHash()
		return ixn
	}

	return append(ixns,
		makeIxn("real", "real", false),
		makeIxn("dying", "real", false),
		makeIxn("gone", "real", false),
		makeIxn("real", "dying", true),
		makeIxn("dying", "dying", true),
		makeIxn("gone", "dying", true),
		makeIxn("real", "gone", true),
		makeIxn("dying", "gone", true),
		makeIxn("gone", "gone", true),
		makeIxn("*", "*", false),
		// invalid sources
		makeIxn("_foo_", "real", true),
		makeIxn("-foo", "real", true),
		makeIxn("foo-", "real", true),
		makeIxn("-foo-", "real", true),
		makeIxn("-foo-bar-", "real", true),
		makeIxn("no spaces allowed", "real", true),
	)
}
