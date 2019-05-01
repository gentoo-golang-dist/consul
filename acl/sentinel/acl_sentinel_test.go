// +build consulent

package sentinel

import (
	"log"
	"os"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/sentinel"
	"github.com/pascaldekloe/goe/verify"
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

	exp := &acl.Policy{KeyPrefixes: []*acl.KeyPolicy{
		&acl.KeyPolicy{
			Prefix:   "foo/",
			Policy:   acl.PolicyWrite,
			Sentinel: acl.Sentinel{Code: "\t\timport \"time\"\n\t\tmain = rule { has_suffix(key,\"svc\") }\n"},
		}}}

	logger := log.New(os.Stderr, "", log.LstdFlags)
	validator := sentinel.New(logger)
	out, err := acl.NewPolicyFromSource("", 0, inp, acl.SyntaxLegacy, validator)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	verify.Values(t, "", out, exp)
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

	exp := &acl.Policy{KeyPrefixes: []*acl.KeyPolicy{
		&acl.KeyPolicy{
			Prefix: "",
			Policy: acl.PolicyRead,
		},
		&acl.KeyPolicy{
			Prefix:   "foo/",
			Policy:   acl.PolicyWrite,
			Sentinel: acl.Sentinel{Code: "import \"time\"\n\t\tmain = rule { time.hour > 8 }"},
		}}}
	out, err := acl.NewPolicyFromSource("", 0, inp, acl.SyntaxLegacy, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	verify.Values(t, "", out, exp)
}
