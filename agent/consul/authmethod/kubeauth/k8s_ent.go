//go:build consulent
// +build consulent

package kubeauth

import (
	"fmt"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

type enterpriseConfig struct {
	// MapNamespaces is used to indicate whether the Validator should attempt
	// to create tokens in Consul namespaces other than the one the corresponding
	// AuthMethod was defined within. This will only work if the AuthMethod exists
	// in the "default" namespace.
	MapNamespaces bool

	// ConsulNamespacePrefix defines a prefix to add to the Kubernetes namespace to
	// translate it into an appropriate Consul namespace.
	ConsulNamespacePrefix string `json:",omitempty"`

	// ConsulNamespaceOverrides defines a static mapping of Kubernetes namespace names
	// to Consul namespace names. The values in this map will override any other namespace
	// selection behavior including usage of the ConsulNamespacePrefix configuration. If
	// the map value is the empty string then that particular Kubernetes namespace will
	// not get mapped but rather the namespace of the AuthMethod will be used.
	ConsulNamespaceOverrides map[string]string `json:",omitempty"`
}

func enterpriseValidation(method *structs.ACLAuthMethod, config *Config) error {
	// Prohibit mixing this kube-specific set of options with the generic option.
	if len(method.NamespaceRules) == 0 {
		return nil
	}

	if config.MapNamespaces {
		return fmt.Errorf("Config.MapNamespaces and NamespaceRules cannot both be set")
	} else if config.ConsulNamespacePrefix != "" {
		return fmt.Errorf("Config.ConsulNamespacePrefix and NamespaceRules cannot both be set")
	} else if len(config.ConsulNamespaceOverrides) > 0 {
		return fmt.Errorf("Config.ConsulNamespaceOverrides and NamespaceRules cannot both be set")
	}

	return nil
}

func (v *Validator) k8sEntMetaFromFields(fields map[string]string) *acl.EnterpriseMeta {
	if v.config.MapNamespaces {
		k8sNamespace := fields[serviceAccountNamespaceField]

		consulNamespace, ok := v.config.ConsulNamespaceOverrides[k8sNamespace]
		if !ok {
			consulNamespace = fmt.Sprintf("%s%s", v.config.ConsulNamespacePrefix, k8sNamespace)
		}

		if consulNamespace != "" {
			return &acl.EnterpriseMeta{Namespace: consulNamespace}
		}
	}
	return nil
}
