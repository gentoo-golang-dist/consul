// +build consulent

package config

import (
	"fmt"
	"io/ioutil"
	"os"

	"github.com/hashicorp/consul/agent/event"
)

const (
	licenseEnvVar     = "CONSUL_LICENSE"
	licensePathEnvVar = "CONSUL_LICENSE_PATH"
)

type EnterpriseRuntimeConfig struct {
	DNSPreferNamespace bool

	// ACLMSPDisableBootstrap is a boolean indicating whether the presence of a
	// service provider token should disable the ACL.Bootstrap RPC endpoint
	ACLMSPDisableBootstrap bool
	// AuditEnabled is used to enable audit logging.
	//
	// hcl: audit = { enabled = (true|false) }
	AuditEnabled bool

	// AuditSinks is used to provide a collection of audit sinks to the event broker.
	//
	// hcl: audit = { sink "something" = {...} }
	AuditSinks []event.AuditSink

	// License is the signed license blob to use for this agent
	LicensePath string
}

// License will load the license from the configured path or
// utilizing the environment variables for discovering it
func (c *EnterpriseRuntimeConfig) License() (string, error) {
	// attempt to load the license from the env var holding a
	// signed license
	if license := os.Getenv(licenseEnvVar); license != "" {
		return license, nil
	}

	// initialize the path to load the license from to the path
	// specified in the configuration
	path := c.LicensePath

	// override the license path using the env var
	if licensePath := os.Getenv(licensePathEnvVar); licensePath != "" {
		path = licensePath
	}

	// read the license from the path
	if path != "" {
		license, err := ioutil.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("error reading from license file %q: %w", path, err)
		}
		return string(license), nil
	}

	// not providing a license gets checked outside of config building
	return "", nil
}
