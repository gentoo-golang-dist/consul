//go:build consulent
// +build consulent

package event

import (
	"strings"

	"golang.org/x/exp/slices"
)

var (
	// endpoints to ignore when logging body of requests
	EndpointsToIgnore = []string{"/v1/kv", "/v1/snapshot", "/v1/acl/oidc/callback", "/v1/txn"}
	//endpoints fields to ignore when redacting data
	UnredactedEndpointFields = map[string][]string{
		"/v1/acl/login":       {"AuthMethod", "Meta"},
		"/v1/acl/logout":      {"AuthMethod", "Meta"},
		"/v1/acl/policy":      {"Name", "Description", "Rules", "Datacenters"},
		"/v1/acl/role":        {"Name", "Description", "Rules", "Datacenters", "ID", "ServiceName", "Datacenter", "NodeName"},
		"v1/catalog/register": {"Tags", "TaggedAddresses"},
	}
	// methods whose request bodies will be audited
	allowedMethods = []string{"POST", "PUT"}
)

func isDenyListed(endpoint string) bool {
	for _, val := range EndpointsToIgnore {
		if strings.Contains(endpoint, val) {
			return true
		}
	}
	return false
}

func ShouldAuditRequestBody(endpoint string, method string) bool {
	if !slices.Contains(allowedMethods, method) {
		return false
	}
	if endpoint == "" {
		return true
	}
	//audit request body by default
	return !isDenyListed(endpoint)
}

func isUnredactedField(field string, endpoint string) bool {
	v := UnredactedEndpointFields[endpoint]
	if v == nil {
		for k, val := range UnredactedEndpointFields {
			if strings.Contains(endpoint, k) {
				v = val
			}
		}
	}

	return v != nil && slices.Contains(v, field)
}
