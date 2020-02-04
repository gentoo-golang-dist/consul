// +build consulent

package config

import (
	"github.com/hashicorp/consul/agent/structs"
)

var entMetaJSON = `{"Namespace": ""}`

var entRuntimeConfigSanitize = `{
	"ACLServiceProviderTokens": [],
	"DNSPreferNamespace": false
}`

var entFullDNSJSONConfig = `,
   "prefer_namespace": true
`

var entFullDNSHCLConfig = `
	prefer_namespace = true
`

var entFullRuntimeConfig = EnterpriseRuntimeConfig{
	DNSPreferNamespace: true,
	ACLServiceProviderTokens: []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "fb0cee1f-2847-467c-99db-a897cff5fd4d",
		},
		{
			AccessorID: "second",
			SecretID:   "1046c8da-e166-4667-897a-aefb343db9db",
		},
	},
}
