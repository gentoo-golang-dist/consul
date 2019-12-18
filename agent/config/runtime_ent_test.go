// +build consulent

package config

var entMetaJSON = `{"Namespace": ""}`

var entRuntimeConfigSanitize = `{"DNSPreferNamespace": false}`

var entFullDNSJSONConfig = `,
   "prefer_namespace": true
`

var entFullDNSHCLConfig = `
	prefer_namespace = true
`

var entFullRuntimeConfig = EnterpriseRuntimeConfig{
	DNSPreferNamespace: true,
}
