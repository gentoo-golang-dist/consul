//go:build consulent
// +build consulent

package gateways

import (
	"context"

	"github.com/hashicorp/consul/agent/consul/controller"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
)

// enqueueJWTProviderReferencedGatewaysAndHTTPRoutes retrieves all gateway and httproute objects, filters to those referencing
// the provided provider, and enqueues the objects for reconciliation
func (r *apiGatewayReconciler) enqueueJWTProviderReferencedGatewaysAndHTTPRoutes(store *state.Store, _ context.Context, req controller.Request) error {
	return nil
}

func (m *gatewayMeta) checkJWTProviders(store *state.Store) (map[structs.ResourceReference]error, error) {
	return nil, nil
}

func checkJWTProvidersForRoute(route *structs.HTTPRouteConfigEntry, store *state.Store) (jwtError error, executionError error) {
	return nil, nil
}

func validateJWTForRoute(store *state.Store, updater *structs.StatusUpdater, httpRoute *structs.HTTPRouteConfigEntry) error {
	return nil
}
