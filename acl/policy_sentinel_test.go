//go:build consulent
// +build consulent

package acl

import (
	"fmt"
	"testing"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
)

func TestIsSentinelValid(t *testing.T) {
	logger := testutil.Logger(t)
	evaluator := sentinel.New(logger)
	defer evaluator.Close()

	tests := []struct {
		aclPolicy        string
		codePolicy       string
		desc             string
		enforcementLevel string
		expectedErr      error
	}{
		{
			aclPolicy:   "write",
			codePolicy:  "\nimport \"strings\" \n main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:        "Valid Policy",
			expectedErr: nil,
		},
		{
			aclPolicy:   "write",
			codePolicy:  "\nimport \"strings\"main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:        "Missing Newline",
			expectedErr: fmt.Errorf("policy:2:17: expected ';', found 'IDENT' main"),
		},
		{
			aclPolicy:   "write",
			codePolicy:  "\nimport \"strings\"\nmain = rule { strings.has_suffix(service,\"Svc\")",
			desc:        "Invalid Syntax",
			expectedErr: fmt.Errorf("policy:3:48: expected '}', found 'EOF'"),
		},
		{
			aclPolicy:        "write",
			codePolicy:       "\nimport \"strings\" \n main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:             "Invalid Enforcement level",
			enforcementLevel: "sadeagle",
			expectedErr:      fmt.Errorf("unsupported enforcement level \"sadeagle\""),
		},
		{
			aclPolicy:   "read",
			codePolicy:  "\nimport \"strings\" \n main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:        "Read acl policies can't have a sentinel policy",
			expectedErr: fmt.Errorf("code is only allowed for write policies"),
		},
	}

	for _, tc := range tests {
		err := isSentinelValid(evaluator, tc.aclPolicy, Sentinel{Code: tc.codePolicy, EnforcementLevel: tc.enforcementLevel})
		if (tc.expectedErr == nil && err != nil) || (tc.expectedErr != nil && tc.expectedErr.Error() != err.Error()) {
			t.Fatalf("Unexpected result for test case %+v, error:%v", tc, err)
		}
	}
}
