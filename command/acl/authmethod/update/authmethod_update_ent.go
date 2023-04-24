//go:build consulent
// +build consulent

package authmethodupdate

import (
	"errors"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
)

type enterpriseCmd struct {
	nsRuleSelector      []string
	nsRuleBindNamespace []string
}

func (c *cmd) initEnterpriseFlags() {
	c.flags.Var(
		(*flags.AppendSliceValue)(&c.nsRuleSelector),
		"namespace-rule-selector",
		"An expression that matches against verified identity "+
			"attributes returned from the auth method during login to "+
			"determine if the namespace rule applies.",
	)

	c.flags.Var(
		(*flags.AppendSliceValue)(&c.nsRuleBindNamespace),
		"namespace-rule-bind-namespace",
		"Namespace to bind on match. Can use ${var} interpolation.",
	)
}

func (c *cmd) enterprisePopulateAuthMethod(method *api.ACLAuthMethod) error {
	if len(c.nsRuleSelector) != len(c.nsRuleBindNamespace) {
		return errors.New("'-namespace-rule-selector' and '-namespace-rule-bind-namespace' must come in pairs")
	}

	if c.noMerge {
		method.NamespaceRules = nil
	}

	for i := 0; i < len(c.nsRuleSelector); i++ {
		rule := &api.ACLAuthMethodNamespaceRule{
			Selector:      c.nsRuleSelector[i],
			BindNamespace: c.nsRuleBindNamespace[i],
		}
		method.NamespaceRules = append(method.NamespaceRules, rule)
	}

	return nil
}
