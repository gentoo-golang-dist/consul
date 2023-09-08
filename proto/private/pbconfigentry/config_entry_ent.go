//go:build consulent
// +build consulent

package pbconfigentry

import "github.com/hashicorp/consul/agent/structs"

func gwJWTRequirementToStructs(m *APIGatewayJWTRequirement) *structs.APIGatewayJWTRequirement {
	var target structs.APIGatewayJWTRequirement
	if m == nil {
		return nil
	}

	target.Providers = make([]*structs.APIGatewayJWTProvider, len(m.Providers))
	for i := range m.Providers {
		target.Providers[i] = &structs.APIGatewayJWTProvider{}
		APIGatewayJWTProviderToStructs(m.Providers[i], target.Providers[i])
	}
	return &target
}

func gwJWTRequirementFromStructs(m *structs.APIGatewayJWTRequirement) *APIGatewayJWTRequirement {
	var target APIGatewayJWTRequirement
	if m == nil {
		return nil
	}

	target.Providers = make([]*APIGatewayJWTProvider, len(m.Providers))
	for i := range m.Providers {
		target.Providers[i] = &APIGatewayJWTProvider{}
		APIGatewayJWTProviderFromStructs(m.Providers[i], target.Providers[i])
	}
	return &target
}

func routeJWTFilterToStructs(m *JWTFilter) *structs.JWTFilter {
	var target structs.JWTFilter
	if m == nil {
		return nil
	}

	target.Providers = make([]*structs.APIGatewayJWTProvider, len(m.Providers))
	for i := range m.Providers {
		target.Providers[i] = &structs.APIGatewayJWTProvider{}
		APIGatewayJWTProviderToStructs(m.Providers[i], target.Providers[i])
	}
	return &target
}

func routeJWTFilterFromStructs(m *structs.JWTFilter) *JWTFilter {
	var target JWTFilter
	if m == nil {
		return nil
	}

	target.Providers = make([]*APIGatewayJWTProvider, len(m.Providers))
	for i := range m.Providers {
		target.Providers[i] = &APIGatewayJWTProvider{}
		APIGatewayJWTProviderFromStructs(m.Providers[i], target.Providers[i])
	}
	return &target
}

func APIGatewayJWTProviderToStructs(s *APIGatewayJWTProvider, t *structs.APIGatewayJWTProvider) {
	if s == nil {
		return
	}

	t.Name = s.Name
	t.VerifyClaims = make([]*structs.APIGatewayJWTClaimVerification, len(s.VerifyClaims))
	for i := range s.VerifyClaims {
		t.VerifyClaims[i] = &structs.APIGatewayJWTClaimVerification{}
		APIGatewayJWTClaimVerificationToStructs(s.VerifyClaims[i], t.VerifyClaims[i])
	}
}

func APIGatewayJWTClaimVerificationToStructs(s *APIGatewayJWTClaimVerification, t *structs.APIGatewayJWTClaimVerification) {
	if s == nil {
		return
	}

	t.Value = s.Value
	t.Path = make([]string, len(s.Path))
	copy(t.Path, s.Path)
}

func APIGatewayJWTProviderFromStructs(s *structs.APIGatewayJWTProvider, t *APIGatewayJWTProvider) {
	if s == nil {
		return
	}

	t.Name = s.Name
	t.VerifyClaims = make([]*APIGatewayJWTClaimVerification, len(s.VerifyClaims))
	for i := range s.VerifyClaims {
		t.VerifyClaims[i] = &APIGatewayJWTClaimVerification{}
		APIGatewayJWTClaimVerificationFromStructs(s.VerifyClaims[i], t.VerifyClaims[i])
	}
}

func APIGatewayJWTClaimVerificationFromStructs(s *structs.APIGatewayJWTClaimVerification, t *APIGatewayJWTClaimVerification) {
	if s == nil {
		return
	}

	t.Value = s.Value
	t.Path = make([]string, len(s.Path))
	copy(t.Path, s.Path)
}
