// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

//go:build consulent
// +build consulent

package structs

// DeepCopy generates a deep copy of *APIGatewayJWTRequirement
func (o *APIGatewayJWTRequirement) DeepCopy() *APIGatewayJWTRequirement {
	var cp APIGatewayJWTRequirement = *o
	if o.Providers != nil {
		for i := range o.Providers {
			if o.Providers[i] != nil {
				cp.Providers[i] = o.Providers[i].DeepCopy()
			}
		}
	}
	return &cp
}

// DeepCopy generates a deep copy of *JWTFilter
func (o *JWTFilter) DeepCopy() *JWTFilter {
	var cp JWTFilter = *o

	if o.Providers != nil {
		for i := range o.Providers {
			if o.Providers[i] != nil {
				cp.Providers[i] = o.Providers[i].DeepCopy()
			}
		}
	}
	return &cp
}

func (o *APIGatewayJWTProvider) DeepCopy() *APIGatewayJWTProvider {
	var cp APIGatewayJWTProvider = *o
	if o.VerifyClaims != nil {
		for i := range o.VerifyClaims {
			if o.VerifyClaims[i] != nil {
				cp.VerifyClaims[i] = o.VerifyClaims[i].DeepCopy()
			}
		}
	}
	return &cp
}

func (o *APIGatewayJWTClaimVerification) DeepCopy() *APIGatewayJWTClaimVerification {
	var cp APIGatewayJWTClaimVerification = *o
	if o.Path != nil {
		cp.Path = make([]string, len(o.Path))
		copy(cp.Path, o.Path)
	}
	return &cp
}
