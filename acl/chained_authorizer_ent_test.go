// +build consulent

package acl

import "testing"

func (authz testAuthorizer) NamespaceRead(string, *EnterpriseAuthorizerContext) EnforcementDecision {
	return EnforcementDecision(authz)
}

func (authz testAuthorizer) NamespaceWrite(string, *EnterpriseAuthorizerContext) EnforcementDecision {
	return EnforcementDecision(authz)
}

func TestChainedAuthorizerEnt(t *testing.T) {
	t.Parallel()

	t.Run("No Authorizers", func(t *testing.T) {
		t.Parallel()

		authz := NewChainedAuthorizer([]Authorizer{})
		checkDenyNamespaceRead(t, authz, "foo", nil)
		checkDenyNamespaceWrite(t, authz, "foo", nil)
	})

	t.Run("Authorizer Defaults", func(t *testing.T) {
		t.Parallel()

		authz := NewChainedAuthorizer([]Authorizer{testAuthorizer(Default)})
		checkDenyNamespaceRead(t, authz, "foo", nil)
		checkDenyNamespaceWrite(t, authz, "foo", nil)
	})

	t.Run("Authorizer No Defaults", func(t *testing.T) {
		t.Parallel()

		authz := NewChainedAuthorizer([]Authorizer{testAuthorizer(Allow)})
		checkAllowNamespaceRead(t, authz, "foo", nil)
		checkAllowNamespaceWrite(t, authz, "foo", nil)
	})

	t.Run("First Found", func(t *testing.T) {
		t.Parallel()

		authz := NewChainedAuthorizer([]Authorizer{testAuthorizer(Deny), testAuthorizer(Allow)})
		checkDenyNamespaceRead(t, authz, "foo", nil)
		checkDenyNamespaceWrite(t, authz, "foo", nil)

		authz = NewChainedAuthorizer([]Authorizer{testAuthorizer(Default), testAuthorizer(Allow)})
		checkAllowNamespaceRead(t, authz, "foo", nil)
		checkAllowNamespaceWrite(t, authz, "foo", nil)
	})
}
