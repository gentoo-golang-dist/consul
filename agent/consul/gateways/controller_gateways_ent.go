//go:build consulent
// +build consulent

package gateways

import (
	"context"
	"fmt"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/agent/consul/controller"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
)

type controllerRequests map[controller.Request]struct{}

// enqueueJWTProviderReferencedGatewaysAndHTTPRoutes retrieves all gateway and httproute objects, filters to those referencing
// the provided provider, and enqueues the objects for reconciliation
func (r *apiGatewayReconciler) enqueueJWTProviderReferencedGatewaysAndHTTPRoutes(store *state.Store, _ context.Context, req controller.Request) error {
	logger := jwtProviderRequestLogger(r.logger, req)

	logger.Trace("jwt provider changed, enqueueing dependent gateways and http-routes")
	defer logger.Trace("finished enqueuing gateways")

	_, gatewayEntries, err := store.ConfigEntriesByKind(nil, structs.APIGateway, req.Meta.WithWildcardNamespace())
	if err != nil {
		logger.Warn("error retrieving api gateways", "error", err)
		return err
	}

	requestSet := make(controllerRequests)

	for _, entry := range gatewayEntries {
		gateway := entry.(*structs.APIGatewayConfigEntry)
		for _, listener := range gateway.Listeners {
			if listener.Override != nil && listener.Override.JWT != nil {
				for _, provider := range listener.Override.JWT.Providers {
					if provider.Name == req.Name {
						requestSet[controller.Request{
							Kind: structs.APIGateway,
							Name: gateway.Name,
							Meta: &gateway.EnterpriseMeta,
						}] = struct{}{}
					}
				}
			}

			if listener.Default != nil && listener.Default.JWT != nil {
				for _, provider := range listener.Default.JWT.Providers {
					if provider.Name == req.Name {
						requestSet[controller.Request{
							Kind: structs.APIGateway,
							Name: gateway.Name,
							Meta: &gateway.EnterpriseMeta,
						}] = struct{}{}
					}
				}
			}
		}
	}

	_, routeEntries, err := store.ConfigEntriesByKind(nil, structs.HTTPRoute, req.Meta.WithWildcardNamespace())
	if err != nil {
		logger.Warn("error retrieving http-routes", "error", err)
		return err
	}

	for _, entry := range routeEntries {
		route := entry.(*structs.HTTPRouteConfigEntry)
		for _, rule := range route.Rules {
			if rule.Filters.JWT == nil {
				continue
			}

			for _, provider := range rule.Filters.JWT.Providers {
				if provider.Name == req.Name {
					requestSet[controller.Request{
						Kind: structs.HTTPRoute,
						Name: route.Name,
						Meta: &route.EnterpriseMeta,
					}] = struct{}{}
				}
			}
		}
	}

	requests := make([]controller.Request, 0, len(requestSet))
	for request := range requestSet {
		requests = append(requests, request)
	}

	r.controller.Enqueue(requests...)

	return nil
}

func (m *gatewayMeta) checkJWTProviders() (map[structs.ResourceReference]error, error) {
	jwtErrors := make(map[structs.ResourceReference]error, 0)
	err := m.eachListener(func(listener *structs.APIGatewayListener, bound *structs.BoundAPIGatewayListener) error {
		listenerRef := structs.ResourceReference{
			Kind:           structs.APIGateway,
			Name:           m.BoundGateway.Name,
			SectionName:    bound.Name,
			EnterpriseMeta: m.BoundGateway.EnterpriseMeta,
		}

		if listener.Override != nil && listener.Override.JWT != nil {
			for _, provider := range listener.Override.JWT.Providers {
				if _, ok := m.jwtProviders[provider.Name]; !ok {
					jwtErrors[listenerRef] = fmt.Errorf("listener referencing unknown JWT providers: %s", provider.Name)
				}
			}
		}

		if listener.Default != nil && listener.Default.JWT != nil {
			for _, provider := range listener.Default.JWT.Providers {
				if _, ok := m.jwtProviders[provider.Name]; !ok {
					jwtErrors[listenerRef] = fmt.Errorf("listener referencing unknown JWT providers: %s", provider.Name)
				}
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	return jwtErrors, nil
}

func (m *gatewayMeta) validateJWTForRoute(httpRoute *structs.HTTPRouteConfigEntry) (bool, map[structs.ResourceReference]error) {
	jwtErrors := make(map[structs.ResourceReference]error)
	didBind := true
	for _, rule := range httpRoute.Rules {
		if rule.Filters.JWT == nil {
			continue
		}
		for _, provider := range rule.Filters.JWT.Providers {
			if _, ok := m.jwtProviders[provider.Name]; !ok {
				didBind = false
				jwtErrors[structs.ResourceReference{
					Kind:           structs.JWTProvider,
					Name:           provider.Name,
					EnterpriseMeta: *httpRoute.GetEnterpriseMeta(),
				}] = fmt.Errorf("route referencing unknown JWT provider: '%s'", provider.Name)
			}
		}

	}
	return didBind, jwtErrors
}

// jwtProviderRequestLogger returns a logger that adds some certificate-specific fields to the given logger
func jwtProviderRequestLogger(logger hclog.Logger, request controller.Request) hclog.Logger {
	meta := request.Meta
	return logger.With("jwt-provider", request.Name, "namespace", meta.NamespaceOrDefault(), "partition", meta.PartitionOrDefault())
}
