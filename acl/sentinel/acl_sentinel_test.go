// +build ent

package sentinel

import (
	"log"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/sentinel"
)

func TestACLPolicy_Sentinel_HCL(t *testing.T) {
	inp := `key "foo/" {
	policy = "write"
	sentinel { code = "
		import \"time\"
		main = rule { has_suffix(key,\"svc\") }"
	}
	}`

	exp := &acl.Policy{Keys: []*acl.KeyPolicy{
		&acl.KeyPolicy{
			Prefix:   "foo/",
			Policy:   acl.PolicyWrite,
			Sentinel: acl.Sentinel{Code: "\n\t\timport \"time\"\n\t\tmain = rule { has_suffix(key,\"svc\") }"},
		}}}

	logger := log.New(os.Stderr, "", log.LstdFlags)
	validator := sentinel.New(logger)
	out, err := acl.Parse(inp, validator)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if !reflect.DeepEqual(out, exp) {
		t.Fatalf("bad: %#v %#v", out, exp)
	}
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

	exp := &acl.Policy{Keys: []*acl.KeyPolicy{
		&acl.KeyPolicy{
			Prefix: "",
			Policy: acl.PolicyRead,
		},
		&acl.KeyPolicy{
			Prefix:   "foo/",
			Policy:   acl.PolicyWrite,
			Sentinel: acl.Sentinel{Code: "import \"time\"\n\t\tmain = rule { time.hour > 8 }"},
		}}}
	out, err := acl.Parse(inp, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if !reflect.DeepEqual(out, exp) {
		t.Fatalf("bad: %#v %#v", out, exp)
	}
}
