//go:build consulent

package structs

import (
	"fmt"

	"github.com/hashicorp/go-multierror"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/envoyextensions/enterprise/localratelimiter"
)

func (e *ProxyConfigEntry) validateEnterpriseMeta() error {
	if e.NamespaceOrDefault() != acl.DefaultNamespaceName {
		return fmt.Errorf("invalid namespace %q, proxy-defaults can only be set in the default namespace", e.Namespace)
	}

	return nil
}

func validateUnusedKeys(unused []string) error {
	var err error

	for _, k := range unused {
		switch {
		case k == "CreateIndex" || k == "ModifyIndex":
		case k == "kind" || k == "Kind":
			// The kind field is used to determine the target, but doesn't need
			// to exist on the target.
		default:
			err = multierror.Append(err, fmt.Errorf("invalid config key %q", k))
		}
	}
	return err
}

func validateInnerEnterpriseMeta(inner, outer *acl.EnterpriseMeta) error {
	var (
		innerPartition = inner.PartitionOrDefault()
		outerPartition = outer.PartitionOrDefault()
	)

	// NOTE: this executes after Normalize() so we can do direct comparisons
	if innerPartition != outerPartition {
		return fmt.Errorf("config-entry in partition %q can not reference services in partition %q", outerPartition, innerPartition)
	}

	return nil
}

func validateExportedServicesName(name string) error {
	if name == "" {
		return fmt.Errorf("Name is required")
	}
	if name == WildcardSpecifier {
		return fmt.Errorf("exported-services Name must be the name of a partition, and not a wildcard")
	}
	return nil
}

func makeEnterpriseConfigEntry(kind, name string) ConfigEntry {
	switch kind {
	case RateLimitIPConfig:
		return &RateLimitIPConfigEntry{Name: name}
	default:
		return nil
	}
}

// validateRatelimit returns an error in CE and returns nil in enterprise.
// The actual validation of the envoy extension is handled at the extension layer.
func validateRatelimit(_ *RateLimits) error {
	return nil
}

func (rl RateLimits) ToEnvoyExtension() *EnvoyExtension {
	local := rl.InstanceLevel
	if local.RequestsPerSecond == 0 && len(local.Routes) == 0 {
		return nil
	}
	routes := make([]map[string]any, len(local.Routes))
	for i, route := range local.Routes {
		routes[i] = map[string]any{
			"PathExact":               route.PathExact,
			"PathPrefix":              route.PathPrefix,
			"PathRegex":               route.PathRegex,
			"RequestsPerSecond":       route.RequestsPerSecond,
			"RequestsMaxBurst":        route.RequestsMaxBurst,
			"RequestsPercentEnabled":  100,
			"RequestsPercentEnforced": 100,
		}
	}
	args := map[string]any{
		"Local": map[string]any{
			"RequestsPerSecond":       local.RequestsPerSecond,
			"RequestsMaxBurst":        local.RequestsMaxBurst,
			"RequestsPercentEnabled":  100,
			"RequestsPercentEnforced": 100,
			"Routes":                  routes,
		},
	}
	return &EnvoyExtension{
		Name:      localratelimiter.Name,
		Required:  true,
		Arguments: args,
	}
}

// GetLocalUpstreamIDs returns the list of non-peer service ids for upstreams defined on this request.
// This is often used for fetching service-defaults config entries.
// The enterprise version will normalize upstream data.
func (s *ServiceConfigRequest) GetLocalUpstreamIDs() []ServiceID {
	var upstreams []ServiceID
	for _, u := range s.UpstreamServiceNames {
		if u.Peer != "" {
			continue
		}
		// Normalize upstreams to inherit the service's tenancy.
		if u.ServiceName.Partition == "" {
			u.ServiceName.Partition = s.EnterpriseMeta.PartitionOrDefault()
		}
		if u.ServiceName.Namespace == "" {
			u.ServiceName.Namespace = s.EnterpriseMeta.NamespaceOrDefault()
		}
		upstreams = append(upstreams, NewServiceID(u.ServiceName.Name, &u.ServiceName.EnterpriseMeta))
	}
	return upstreams
}
