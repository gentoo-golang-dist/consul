//go:build consulent
// +build consulent

package proxycfgglue

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpartition"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestServerResolvedServiceConfig_Enterprise(t *testing.T) {
	t.Run("local queries are served from the state store in the correct partition", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		const (
			serviceName   = "web"
			partitionName = "part1"
			datacenter    = "dc1"
		)

		store := state.NewStateStore(nil)
		nextIndex := indexGenerator()

		entMeta := acl.NewEnterpriseMetaWithPartition(partitionName, acl.DefaultNamespaceName)

		// Create partition
		require.NoError(t, store.PartitionWrite(nextIndex(), &pbpartition.Partition{Name: partitionName}))

		require.NoError(t, store.EnsureConfigEntry(nextIndex(), &structs.ServiceConfigEntry{
			Name:           serviceName,
			Protocol:       "http",
			EnterpriseMeta: entMeta,
		}))

		authz := newStaticResolver(
			policyAuthorizer(t, fmt.Sprintf(`partition "%s" { service "%s" { policy = "read" }}`, partitionName, serviceName)),
		)

		dataSource := ServerResolvedServiceConfig(ServerDataSourceDeps{
			Datacenter:  datacenter,
			ACLResolver: authz,
			GetStore:    func() Store { return store },
		}, nil)

		eventCh := make(chan proxycfg.UpdateEvent)
		require.NoError(t, dataSource.Notify(ctx, &structs.ServiceConfigRequest{
			Datacenter:     datacenter,
			Name:           serviceName,
			EnterpriseMeta: entMeta,
		}, "", eventCh))

		testutil.RunStep(t, "initial state", func(t *testing.T) {
			result := getEventResult[*structs.ServiceConfigResponse](t, eventCh)
			require.Equal(t, map[string]any{"protocol": "http"}, result.ProxyConfig)
		})

		testutil.RunStep(t, "write proxy defaults", func(t *testing.T) {
			require.NoError(t, store.EnsureConfigEntry(nextIndex(), &structs.ProxyConfigEntry{
				Name:           structs.ProxyConfigGlobal,
				Mode:           structs.ProxyModeDirect,
				EnterpriseMeta: entMeta,
			}))
			result := getEventResult[*structs.ServiceConfigResponse](t, eventCh)
			require.Equal(t, structs.ProxyModeDirect, result.Mode)
		})

		testutil.RunStep(t, "delete service config", func(t *testing.T) {
			require.NoError(t, store.DeleteConfigEntry(nextIndex(), structs.ServiceDefaults, serviceName, &entMeta))

			result := getEventResult[*structs.ServiceConfigResponse](t, eventCh)
			require.Empty(t, result.ProxyConfig)
		})

		testutil.RunStep(t, "revoke access", func(t *testing.T) {
			authz.SwapAuthorizer(acl.DenyAll())

			require.NoError(t, store.EnsureConfigEntry(nextIndex(), &structs.ServiceConfigEntry{
				Name:           serviceName,
				Protocol:       "http",
				EnterpriseMeta: entMeta,
			}))

			expectNoEvent(t, eventCh)
		})
	})
}
