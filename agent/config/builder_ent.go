// +build consulent

package config

func (b *Builder) BuildEnterpriseRuntimeConfig(c *Config) (EnterpriseRuntimeConfig, error) {
	return EnterpriseRuntimeConfig{
		DNSPreferNamespace: b.boolVal(c.DNS.EnterpriseDNSConfig.PreferNamespace),
	}, nil
}
