// +build ent

package acl

import (
	"log"
	"os"
	"testing"

	"github.com/hashicorp/consul/sentinel"
)

func TestIsSentinelValid(t *testing.T) {
	logger := log.New(os.Stderr, "", log.LstdFlags)
	evaluator := sentinel.New(logger)

	tests := []struct {
		aclPolicy        string
		codePolicy       string
		desc             string
		enforcementLevel string
		expectedPass     bool
	}{
		{
			aclPolicy:    "write",
			codePolicy:   "\nimport \"strings\" \n main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:         "Valid Policy",
			expectedPass: true,
		},
		{
			aclPolicy:    "write",
			codePolicy:   "\nimport \"strings\"main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:         "Missing Newline",
			expectedPass: false,
		},
		{
			aclPolicy:    "write",
			codePolicy:   "\nimport \"strings\"\nmain = rule { strings.has_suffix(service,\"Svc\")",
			desc:         "Invalid Syntax",
			expectedPass: false,
		},
		{
			aclPolicy:        "write",
			codePolicy:       "\nimport \"strings\" \n main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:             "Invalid Enforcement level",
			enforcementLevel: "sadeagle",
			expectedPass:     false,
		},
		{
			aclPolicy:    "read",
			codePolicy:   "\nimport \"strings\" \n main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:         "Read acl policies can't have a sentinel policy",
			expectedPass: false,
		},
	}

	for _, tc := range tests {
		err := isSentinelValid(evaluator, tc.aclPolicy, Sentinel{Code: tc.codePolicy, EnforcementLevel: tc.enforcementLevel})
		success := err == nil
		if success != tc.expectedPass {
			t.Fatalf("Unexpected result for test case %+v, error:%v", tc, err)
		}
	}
}
