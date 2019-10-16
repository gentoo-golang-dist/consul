// +build consulent

package acl

import (
	"fmt"

	"github.com/hashicorp/consul/sentinel"
)

// Sentinel defines a snippet of Sentinel code that can be attached to a policy.
type Sentinel struct {
	Code             string
	EnforcementLevel string
}

// EnterpriseRule
type EnterpriseRule struct {
	Sentinel Sentinel `hcl:"sentinel"`
}

func (r *EnterpriseRule) Validate(policy string, conf *EnterpriseACLConfig) error {
	if conf == nil {
		return nil
	}
	return isSentinelValid(conf.Sentinel, policy, r.Sentinel)
}

// EnterprisePolicyRules stub
type EnterprisePolicyRules struct{}

func (r *EnterprisePolicyRules) Validate(*EnterpriseACLConfig) error {
	// nothing to validate
	return nil
}

// isSentinelValid makes sure the given sentinel block is valid, and will skip
// out if the evaluator is nil.
func isSentinelValid(sentinel sentinel.Evaluator, basicPolicy string, sp Sentinel) error {
	// Sentinel not enabled at all, or for this policy.
	if sentinel == nil {
		return nil
	}
	if sp.Code == "" {
		return nil
	}

	access, err := AccessLevelFromString(basicPolicy)
	if err != nil {
		return err
	}
	// We only allow sentinel code on write policies at this time.
	if access != AccessWrite {
		return fmt.Errorf("code is only allowed for write policies")
	}

	// Validate the sentinel parts.
	switch sp.EnforcementLevel {
	case "", "soft-mandatory", "hard-mandatory":
		// OK
	default:
		return fmt.Errorf("unsupported enforcement level %q", sp.EnforcementLevel)
	}
	return sentinel.Compile(sp.Code)
}
