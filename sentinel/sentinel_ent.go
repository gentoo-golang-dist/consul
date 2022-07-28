//go:build consulent
// +build consulent

package sentinel

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/sentinel/sentinel"
	"time"
)

type SentinelEvaluator struct {
	sentinel *sentinel.Sentinel
	logger   hclog.Logger
}

const evalTimeout = 1 * time.Minute

func New(logger hclog.Logger) Evaluator {
	return NewSentinelEvaluator(evalTimeout, logger)
}

func NewSentinelEvaluator(evalTimeout time.Duration, logger hclog.Logger) *SentinelEvaluator {

	// Grab all of the standard library imports, this includes time/string etc
	stdlib := sentinel.ImportsMap(sentinel.StdImports())
	stdlib.Denylist([]string{"http"})

	sentinel := sentinel.New(&sentinel.Config{
		EvalTimeout: evalTimeout,
		Imports:     stdlib,
	})

	return &SentinelEvaluator{sentinel, logger.Named(logging.Sentinel)}
}

// Implements the CodePolicyValidator interface
func (se *SentinelEvaluator) Compile(policy string) error {
	if policy == "" {
		return nil
	}

	_, _, err := se.sentinel.Compile("policy", policy)
	return err
}

// Implements the CodePolicyValidator interface
func (se *SentinelEvaluator) Execute(policy string, enforcementLevel string, injectedData map[string]interface{}) bool {
	if policy == "" {
		return true
	}

	policyId := sha256Hash(policy, enforcementLevel)
	p := se.sentinel.Policy(policyId)
	var ps []*sentinel.Policy
	if p.Ready() {
		ps = append(ps, p)
	} else {
		// Policy is not ready, meaning we need to parse and set this up.
		f, fset, err := se.sentinel.Compile("policy", policy)
		if err != nil {
			// We validate policies on write, so this shouldn't happen.
			// We log this too since this is a definite error.
			se.logger.Error(
				"failed to parse policy after write",
				"policy", policy,
				"error", err,
			)
			p.Unlock()
			return false
		}

		// Set the policy and declare it is ready
		p.SetPolicy(f, fset)

		// If we have a level, set the enforcement level
		if isValidEnforcementLevel(enforcementLevel) {
			p.SetLevel(sentinel.EnforcementLevel(enforcementLevel))
		} else {
			se.logger.Error("unknown enforcement level", "level", enforcementLevel)
			return false
		}

		// Set ready, check for errors since this will validate the policy
		if err := p.SetReady(); err != nil {
			se.logger.Error("Error when preparing sentinel policy", "error", err)
			return false
		}

		ps = append(ps, p)
	}
	// Defer unlocking
	if len(ps) > 0 {
		defer func() {
			for _, p := range ps {
				p.Unlock()
			}
		}()
	}
	err := se.evalInternal(ps, injectedData, enforcementLevel)
	if err != nil {
		se.logger.Error("Sentinel policy evaluation error", "error", err)
		return false
	}
	return true
}

func isValidEnforcementLevel(enforcementLevel string) bool {
	switch sentinel.EnforcementLevel(enforcementLevel) {
	case sentinel.Advisory, sentinel.HardMandatory, sentinel.SoftMandatory:
		return true
	default:
		return false
	}

}

// Evaluate runs the Sentinel policies, returning a non-nil error
// if they fail for any reason. Under any failure, the request should
// be halted.
func (se *SentinelEvaluator) evalInternal(ps []*sentinel.Policy, injectedData map[string]interface{}, enforcementLevel string) error {

	// No policies? Do nothing.
	if len(ps) == 0 {
		return nil
	}

	// Evaluate the policies
	result := se.sentinel.Eval(ps, &sentinel.EvalOpts{
		Data: injectedData,
	})
	if !result.Result {
		// We check the result first because if it failed and contains
		// an error then our result trace below will show the error message.
		return fmt.Errorf("%s\n\n%s", "Sentinel Policy Evaluation Failed", result.String())
	}
	if result.Error != nil {
		return result.Error
	}

	return nil
}

func (se *SentinelEvaluator) Close() {
	se.sentinel.Close()
}

func sha256Hash(policy string, enforcementLevel string) string {
	hasher := sha256.New()
	hasher.Write([]byte(policy))
	hasher.Write([]byte(enforcementLevel))
	return hex.EncodeToString(hasher.Sum(nil))
}
