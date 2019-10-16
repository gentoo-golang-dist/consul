// +build consulent

package acl

func (s *StaticAuthorizer) NamespaceRead(string, *EnterpriseAuthorizerContext) EnforcementDecision {
	if s.defaultAllow {
		return Allow
	}
	return Deny
}

func (s *StaticAuthorizer) NamespaceWrite(string, *EnterpriseAuthorizerContext) EnforcementDecision {
	if s.defaultAllow {
		return Allow
	}
	return Deny
}
