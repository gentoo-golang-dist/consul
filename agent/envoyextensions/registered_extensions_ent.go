//go:build consulent

package envoyextensions

import (
	faultinjection "github.com/hashicorp/consul/agent/envoyextensions/enterprise/fault-injection"
	"github.com/hashicorp/consul/agent/envoyextensions/enterprise/localratelimiter"
)

var enterpriseExtensionConstructors = map[string]extensionConstructor{
	localratelimiter.Name: localratelimiter.Constructor, // Not exposed in api
	faultinjection.Name:   faultinjection.Constructor,   // Not exposed in api
}
