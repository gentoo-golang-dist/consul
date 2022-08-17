package oldhcl

import (
	"io/ioutil"
	"path/filepath"
	"testing"

	"github.com/hashicorp/hcl"
	"github.com/stretchr/testify/require"
)

func TestMaybeCorrectMultilineStrings(t *testing.T) {
	type Sentinel struct {
		Code             string
		EnforcementLevel string
	}
	type KeyPolicy struct {
		Prefix   string `hcl:",key"`
		Policy   string
		Sentinel Sentinel
	}
	type LegacyPolicy struct {
		Keys []*KeyPolicy `hcl:"key,expand"`
	}

	table := []struct {
		name   string
		input  string
		output string
	}{
		{
			"old-multiline-hcl",
			aclWithSentinelRulesOldHCL,
			aclWithSentinelRulesOldHCL_corrected,
		},
		{
			"new-multiline-hcl",
			aclWithSentinelRulesNewHCL,
			"",
		},
		// Verify that we don't use an "EOF" token if it looks like the original
		// sentinel policy contains "EOF" on a line by itself. This is probably
		// invalid sentinel but just be safe in case it is valid.
		{
			"old-multline-hcl-degenerate-sentinel",
			aclWithSentinelRulesOldHCL_degenerate,
			aclWithSentinelRulesOldHCL_degenerate_corrected,
		},
		// Also verify that if you have EOF and CONSUL_EOF_0 we use
		// CONSUL_EOF_1 instead.
		{
			"old-multline-hcl-extra-degenerate-sentinel",
			aclWithSentinelRulesOldHCL_extra_degenerate,
			aclWithSentinelRulesOldHCL_extra_degenerate_corrected,
		},
	}

	for _, tc := range table {
		t.Run(tc.name, func(t *testing.T) {
			fixedRules := MaybeCorrectMultilineStrings(tc.input)
			require.Equal(t, tc.output, fixedRules, "corrected")

			lp := &LegacyPolicy{}
			err := hcl.Decode(lp, fixedRules)
			require.NoError(t, err, "should decode without error")
		})
	}
}

var aclWithSentinelRulesOldHCL = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = "import \"strings\"
			main = rule { strings.has_prefix(value, \"magic\") }"
	}
}
`
var aclWithSentinelRulesOldHCL_corrected = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = <<EOF
import "strings"
			main = rule { strings.has_prefix(value, "magic") }
EOF

	}
}
`

var aclWithSentinelRulesNewHCL = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = <<EOF
			import "strings"
			main = rule { strings.has_prefix(value,"magic") }
EOF
	}
}
`

var aclWithSentinelRulesOldHCL_degenerate = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = "import \"strings\"
EOF
			main = rule { strings.has_prefix(value, \"magic\") }"
	}
}
`
var aclWithSentinelRulesOldHCL_degenerate_corrected = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = <<CONSUL_EOF_0
import "strings"
EOF
			main = rule { strings.has_prefix(value, "magic") }
CONSUL_EOF_0

	}
}
`

var aclWithSentinelRulesOldHCL_extra_degenerate = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = "import \"strings\"
EOF
CONSUL_EOF_0
			main = rule { strings.has_prefix(value, \"magic\") }"
	}
}
`
var aclWithSentinelRulesOldHCL_extra_degenerate_corrected = `
key "" {
	policy = "deny"
}
key "test" {
	policy = "write"
	sentinel {
		code = <<CONSUL_EOF_1
import "strings"
EOF
CONSUL_EOF_0
			main = rule { strings.has_prefix(value, "magic") }
CONSUL_EOF_1

	}
}
`

// Extracted from 'TestDecode_interface' and trimmed down to just verify
// our new correction logic.
func TestMaybeCorrectMultilineStrings_via_old_TestDecode_interface(t *testing.T) {
	// This is the directory where our test fixtures are.
	const fixtureDir = "./test-fixtures"

	cases := []struct {
		File      string
		Corrected string // empty if not corrected
	}{
		{
			"basic.hcl",
			"",
		},
		{
			"basic_squish.hcl",
			"",
		},
		{
			"empty.hcl",
			"",
		},
		{
			"tfvars.hcl",
			"",
		},
		{
			"escape.hcl",
			"",
		},
		{
			"float.hcl",
			"",
		},
		{
			"multiline_bad.hcl",
			"", // BAD
		},
		{
			"multiline_literal.hcl",
			"multiline_literal = <<EOF\nhello\n  world\nEOF\n",
		},
		{
			// This obviously looks bad, but this code is only used for fixing
			// consul legacy acl tokens which don't use HIL syntax.
			"multiline_literal_with_hil.hcl",
			"multiline_literal_with_hil = <<EOF\n${hello\n  world}\nEOF\n",
		},
		{
			"multiline_no_marker.hcl",
			"", // BAD
		},
		{
			"multiline.hcl",
			"",
		},
		{
			"multiline_indented.hcl",
			"",
		},
		{
			"multiline_no_hanging_indent.hcl",
			"",
		},
		{
			"multiline_no_eof.hcl",
			"",
		},
		{
			"multiline.json",
			"",
		},
		{
			"null_strings.json",
			"",
		},
		{
			"scientific.json",
			"",
		},
		{
			"scientific.hcl",
			"",
		},
		{
			"terraform_heroku.hcl",
			"",
		},
		{
			"structure_multi.hcl",
			"",
		},
		{
			"structure_multi.json",
			"",
		},
		{
			"list_of_lists.hcl",
			"",
		},
		{
			"list_of_maps.hcl",
			"",
		},
		{
			"assign_deep.hcl",
			"",
		},
		{
			"structure_list.hcl",
			"",
		},
		{
			"structure_list.json",
			"",
		},
		{
			"structure_list_deep.json",
			"",
		},

		{
			"structure_list_empty.json",
			"",
		},

		{
			"nested_block_comment.hcl",
			"",
		},

		{
			"unterminated_block_comment.hcl",
			"", // BAD
		},

		{
			"unterminated_brace.hcl",
			"", // BAD
		},

		{
			"nested_provider_bad.hcl",
			"", // BAD
		},

		{
			"object_list.json",
			"",
		},
		// Terraform GH-8295 sanity test that basic decoding into
		// interface{} works.
		{
			"terraform_variable_invalid.json",
			"",
		},
		{
			"interpolate.json",
			"",
		},
		{
			"block_assign.hcl",
			"", // BAD
		},
		{
			"escape_backslash.hcl",
			"",
		},
		{
			"git_crypt.hcl",
			"", // BAD
		},
		{
			"object_with_bool.hcl",
			"",
		},
	}

	for _, tc := range cases {
		t.Run(tc.File, func(t *testing.T) {
			d, err := ioutil.ReadFile(filepath.Join(fixtureDir, tc.File))
			require.NoError(t, err)

			corrected := MaybeCorrectMultilineStrings(string(d))
			require.Equal(t, tc.Corrected, corrected)
		})
	}
}
