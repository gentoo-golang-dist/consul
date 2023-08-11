//go:build consulent
// +build consulent

package structs

import (
	"testing"

	"github.com/hashicorp/consul/acl"
)

func TestJWTProviderConfigEntry_ValidateAndNormalize_Ent(t *testing.T) {

	cases := map[string]configEntryTestcase{
		"invalid jwt-provider - with non default namespace": {
			entry: &JWTProviderConfigEntry{
				Kind:           JWTProvider,
				EnterpriseMeta: acl.EnterpriseMeta{Namespace: "baz"},
				Name:           "test-jwt-provider",
				Issuer:         "iss",
				Audiences:      []string{"api", "web"},
				CacheConfig: &JWTCacheConfig{
					Size: 30,
				},
				JSONWebKeySet: &JSONWebKeySet{
					Remote: &RemoteJWKS{
						FetchAsynchronously: true,
						URI:                 "https://example.com/.well-known/jwks.json",
						RetryPolicy: &JWKSRetryPolicy{
							RetryPolicyBackOff: &RetryPolicyBackOff{
								BaseInterval: tenSeconds,
								MaxInterval:  hundredSeconds,
							},
						},
						JWKSCluster: &JWKSCluster{
							DiscoveryType:  "STATIC",
							ConnectTimeout: connectTimeout,
							TLSCertificates: &JWKSTLSCertificate{
								TrustedCA: &JWKSTLSCertTrustedCA{
									Filename: "myfile.cert",
								},
							},
						},
					},
				},
				Forwarding: &JWTForwardingConfig{
					HeaderName: "Some-Header",
				},
				Locations: []*JWTLocation{
					{
						Cookie: &JWTLocationCookie{
							Name: "SomeCookie",
						},
					},
				},
				ClockSkewSeconds: 20,
			},
			validateErr: "jwt config entries can only be set in the default namespace",
		},
	}

	testConfigEntryNormalizeAndValidate(t, cases)
}
