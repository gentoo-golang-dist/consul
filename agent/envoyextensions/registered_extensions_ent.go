//go:build consulent

package envoyextensions

import "github.com/hashicorp/consul/agent/envoyextensions/enterprise/localratelimiter"

var enterpriseExtensionConstructors = map[string]extensionConstructor{
	localratelimiter.Name: localratelimiter.Constructor, // Not exposed in api
}
