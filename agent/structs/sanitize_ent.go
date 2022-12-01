//go:build consulent
// +build consulent

package structs

import "github.com/hashicorp/consul/lib/oldhcl"

// SanitizeLegacyACLToken will fix any old multiline HCL strings in legacy
// token Sentinel policies into heredocs. If the token was updated and
// previously had a Hash set, this will also update it.
//
// DEPRECATED (ACL-Legacy-Compat)
func SanitizeLegacyACLToken(token *ACLToken) {
	if token.Rules == "" {
		return // new style token is safe
	}

	correctedHCL := oldhcl.MaybeCorrectMultilineStrings(token.Rules)
	if correctedHCL != "" {
		token.Rules = correctedHCL
		if len(token.Hash) > 0 { // Only update the hash if it has a hash.
			token.SetHash(true)
		}
	}
}

// SanitizeLegacyACLTokenRules will fix any old multiline HCL strings in legacy
// token Sentinel policies into heredocs.
//
// DEPRECATED (ACL-Legacy-Compat)
func SanitizeLegacyACLTokenRules(rules string) string {
	return oldhcl.MaybeCorrectMultilineStrings(rules)
}
