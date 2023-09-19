//go:build consulent
// +build consulent

package templatedpolicy

import "testing"

func TestFormatTemplatedPolicy(t *testing.T) {
	testFormatTemplatedPolicy(t, "FormatTemplatedPolicy/ent")
}

func TestFormatTemplatedPolicyList(t *testing.T) {
	testFormatTemplatedPolicyList(t, "FormatTemplatedPolicyList/ent")
}
