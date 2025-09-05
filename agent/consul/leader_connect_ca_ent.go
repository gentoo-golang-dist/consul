//go:build consulent

package consul

import (
	"github.com/hashicorp/consul/agent/connect"
)

func (c *CAManager) validateSupportedIdentityScopesInCertificate(spiffeID connect.CertURI) error {
	return nil
}
