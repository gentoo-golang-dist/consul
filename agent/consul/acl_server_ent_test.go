// +build consulent

package consul

import (
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"os"
	"reflect"
	"testing"
)

func TestMSPTokenResolution(t *testing.T) {
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = false
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
		{
			AccessorID: "second",
			SecretID:   "b7e6fecf-9573-4209-aa76-e783fe3d9445",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	identity, authz := s1.ResolveEntTokenToIdentityAndAuthorizer(tokens[0].SecretID)

	if got := identity.SecretToken(); got != tokens[0].SecretID {
		t.Fatalf("expected token %q, got %q", tokens[0].SecretID, got)
	}

	want := string(structs.ACLTokenServiceProvider) + ":" + tokens[0].AccessorID
	if got := identity.ID(); got != want {
		t.Fatalf("expected token %q, got %q", want, got)
	}

	if !reflect.DeepEqual(authz, acl.ManageAll()) {
		t.Fatalf("MSP token should resolve to manageAll static authorizer")
	}
}

func TestValidateEnterpriseToken_ACLsDisabled(t *testing.T) {
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = false
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
		{
			AccessorID: "second",
			SecretID:   "b7e6fecf-9573-4209-aa76-e783fe3d9445",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	identity, _ := s1.ResolveEntTokenToIdentityAndAuthorizer("fake-token")
	if err := s1.validateEnterpriseToken(identity); err != nil {
		t.Fatalf("validation should pass regardless of token if ACLs are disabled")
	}
}

func TestValidateEnterpriseToken_ACLsEnabled(t *testing.T) {
	t.Parallel()

	dir1, s1 := testServerWithConfig(t, func(c *Config) {
		c.ACLsEnabled = true
		c.ACLMasterToken = "root"
	})
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	tokens := []structs.ServiceProviderToken{
		{
			AccessorID: "first",
			SecretID:   "14ee403c-c2e3-476b-8a54-516ca0f0ec2b",
		},
		{
			AccessorID: "second",
			SecretID:   "b7e6fecf-9573-4209-aa76-e783fe3d9445",
		},
	}
	s1.tokens.UpdateServiceProviderTokens(tokens)

	identity, _ := s1.ResolveEntTokenToIdentityAndAuthorizer(tokens[0].SecretID)
	if err := s1.validateEnterpriseToken(identity); err != nil {
		t.Fatalf("validation should pass, since MSP tokens are configured and one was provided")
	}

	identity, _ = s1.ResolveEntTokenToIdentityAndAuthorizer("bad token")
	if err := s1.validateEnterpriseToken(identity); !acl.IsErrPermissionDenied(err) {
		t.Fatalf("MSP token must be provided if they are configured in token store")
	}

	identity, _ = s1.ResolveEntTokenToIdentityAndAuthorizer("root")
	if err := s1.validateEnterpriseToken(identity); !acl.IsErrPermissionDenied(err) {
		t.Fatalf("MSP token must be provided if they are configured in token store")
	}

	// Delete MSP tokens
	s1.tokens.UpdateServiceProviderTokens(nil)
	identity, _ = s1.ResolveEntTokenToIdentityAndAuthorizer("fake-token")
	if err := s1.validateEnterpriseToken(identity); err != nil {
		t.Fatalf("nil identity should be allowed if no MSP tokens are configured")
	}
}
