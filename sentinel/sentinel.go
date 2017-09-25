// +build ent

package sentinel

import (
	"fmt"
	"log"
	"time"

	"crypto/md5"
	"encoding/hex"
	"errors"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/sentinel/sentinel"
)

type SentinelEvaluator struct {
	sentinel *sentinel.Sentinel
	logger   *log.Logger
}

const errPermissionDenied = "Permission denied"
const evalTimeout = 1 * time.Minute

func New(logger *log.Logger) Evaluator {
	return NewSentinelEvaluator(evalTimeout, logger)
}

func NewSentinelEvaluator(evalTimeout time.Duration, logger *log.Logger) *SentinelEvaluator {

	// Grab all of the standard library imports, this includes time/string etc
	stdlib := sentinel.StdImports()

	sentinel := sentinel.New(&sentinel.Config{
		EvalTimeout: evalTimeout,
		Imports:     stdlib,
	})

	return &SentinelEvaluator{sentinel, logger}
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

	policyId := md5Hash(policy, enforcementLevel)
	p := se.sentinel.Policy(policyId)
	var result []*sentinel.Policy
	if p.Ready() {
		result = append(result, p)
	} else {
		// Policy is not ready, meaning we need to parse and set this up.
		f, fset, err := se.sentinel.Compile("policy", policy)
		if err != nil {
			// We validate policies on write, so this shouldn't happen.
			// We log this too since this is a definite error.
			se.logger.Printf(
				"[ERR] consul.sentinel: failed to parse policy %q after write: %s",
				policy, err)
			p.Unlock()
			return false
		}

		// Set the policy and declare it is ready
		p.SetPolicy(f, fset)

		// If we have a level, set the enforcement level
		if isValidEnforcementLevel(enforcementLevel) {
			p.SetLevel(sentinel.EnforcementLevel(enforcementLevel))
		} else {
			se.logger.Printf("[ERR] consul.sentinel: unknown enforcement level :%v", enforcementLevel)
			return false
		}

		// Set ready, check for errors since this will validate the policy
		if err := p.SetReady(); err != nil {
			se.logger.Printf("Error when preparing sentinel policy :%v", err)
			return false
		}

		result = append(result, p)
	}
	sentinelData := unpackInjectedVars(injectedData)
	err := se.evalInternal(result, sentinelData, enforcementLevel)
	if err != nil {
		se.logger.Printf("Sentinel policy evaluation error:%v", err)
		return false
	}
	return true
}

func unpackInjectedVars(injectedData map[string]interface{}) map[string]interface{} {
	ret := make(map[string]interface{})
	for key, value := range injectedData {
		switch data := value.(type) {
		case int, string, bool, uint64:
			ret[key] = value
		case *api.Node:
			ret["node_id"] = data.ID
			ret["node"] = data.Node
			ret["node_meta"] = data.Meta
		case *api.AgentService:
			ret["service"] = data.Service
			ret["tags"] = data.Tags
			ret["service_id"] = data.ID
			ret["port"] = data.Port
			ret["address"] = data.Address
		}
	}
	return ret
}

func isValidEnforcementLevel(enforcementLevel string) bool {
	return enforcementLevel == string(sentinel.Advisory) || enforcementLevel == string(sentinel.HardMandatory) || enforcementLevel == string(sentinel.SoftMandatory)
}

// Evaluate runs the Sentinel policies, returning a non-nil error
// if they fail for any reason. Under any failure, the request should
// be halted.
func (se *SentinelEvaluator) evalInternal(ps []*sentinel.Policy, injectedData map[string]interface{}, enforcementLevel string) error {

	// No policies? Do nothing.
	if len(ps) == 0 {
		return nil
	}

	// Defer unlocking all policies
	if len(ps) > 0 {
		defer func() {
			for _, p := range ps {
				p.Unlock()
			}
		}()
	}

	// Evaluate the policies
	result := se.sentinel.Eval(ps, &sentinel.EvalOpts{
		Data: injectedData,
	})
	if !result.Result {
		// We check the result first because if it failed and contains
		// an error then our result trace below will show the error message.
		return fmt.Errorf("%s\n\n%s", errors.New(errPermissionDenied), result.String())
	}
	if result.Error != nil {
		return result.Error
	}

	return nil
}

func md5Hash(policy string, enforcementLevel string) string {
	hasher := md5.New()
	hasher.Write([]byte(policy))
	hasher.Write([]byte(enforcementLevel))
	return hex.EncodeToString(hasher.Sum(nil))
}
