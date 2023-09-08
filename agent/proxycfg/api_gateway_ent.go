//go:build consulent
// +build consulent

package proxycfg

import (
	"context"
	"fmt"

	"github.com/hashicorp/consul/agent/structs"
)

func watchJWTProviders(ctx context.Context, h *handlerAPIGateway) error {
	// Watch for JWT provider updates.
	// While we could optimize by only watching providers referenced by routes/gateways,
	// this should be okay because we expect few JWT providers and infrequent JWT
	// provider updates.
	err := h.dataSources.ConfigEntryList.Notify(ctx, &structs.ConfigEntryQuery{
		Kind:           structs.JWTProvider,
		Datacenter:     h.source.Datacenter,
		QueryOptions:   structs.QueryOptions{Token: h.token},
		EnterpriseMeta: *structs.DefaultEnterpriseMetaInPartition(h.proxyID.PartitionOrDefault()),
	}, jwtProviderID, h.ch)
	if err != nil {
		return err
	}

	return nil
}

func setJWTProvider(u UpdateEvent, snap *ConfigSnapshot) error {
	resp, ok := u.Result.(*structs.IndexedConfigEntries)

	if !ok {
		return fmt.Errorf("invalid type for response: %T", u.Result)
	}

	providers := make(map[string]*structs.JWTProviderConfigEntry, len(resp.Entries))
	for _, entry := range resp.Entries {
		jwtEntry, ok := entry.(*structs.JWTProviderConfigEntry)
		if !ok {
			return fmt.Errorf("invalid type for response: %T", entry)
		}
		providers[jwtEntry.Name] = jwtEntry
	}

	snap.JWTProviders = providers
	return nil
}
