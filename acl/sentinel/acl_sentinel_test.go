// +build consulent

package sentinel

import (
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sentinel"
	"github.com/stretchr/testify/require"
)

func TestACLPolicy_Sentinel_HCL(t *testing.T) {
	inp := `key "foo/" {
	policy = "write"
	sentinel { code = <<EOF
		import "time"
		main = rule { has_suffix(key,"svc") }
EOF
	}
	}`

	exp := &acl.Policy{PolicyRules: acl.PolicyRules{KeyPrefixes: []*acl.KeyRule{
		&acl.KeyRule{
			Prefix:         "foo/",
			Policy:         acl.PolicyWrite,
			EnterpriseRule: acl.EnterpriseRule{Sentinel: acl.Sentinel{Code: "\t\timport \"time\"\n\t\tmain = rule { has_suffix(key,\"svc\") }\n"}},
		}}}}

	logger := testutil.TestLogger(t)
	validator := sentinel.New(logger)
	defer validator.Close()
	out, err := acl.NewPolicyFromSource("", 0, inp, acl.SyntaxLegacy, &acl.Config{EnterpriseConfig: acl.EnterpriseConfig{Sentinel: validator}}, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	require.Equal(t, exp, out)
}

func TestACLPolicy_Sentinel_JSON(t *testing.T) {
	inp := `{
	"key": {
		"": {
			"policy": "read"
		},
		"foo/": {
			"policy": "write",
			"sentinel" : {
	               "code" : "import \"time\"\n\t\tmain = rule { time.hour > 8 }"
	                     }
		},
	},
    }`

	exp := &acl.Policy{PolicyRules: acl.PolicyRules{KeyPrefixes: []*acl.KeyRule{
		&acl.KeyRule{
			Prefix: "",
			Policy: acl.PolicyRead,
		},
		&acl.KeyRule{
			Prefix:         "foo/",
			Policy:         acl.PolicyWrite,
			EnterpriseRule: acl.EnterpriseRule{Sentinel: acl.Sentinel{Code: "import \"time\"\n\t\tmain = rule { time.hour > 8 }"}},
		}}}}
	out, err := acl.NewPolicyFromSource("", 0, inp, acl.SyntaxLegacy, nil, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	require.Equal(t, exp, out)
}
