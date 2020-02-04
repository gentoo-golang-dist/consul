// +build consulent

package token

import (
	"github.com/hashicorp/consul/agent/structs"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStore_ServiceProviderToken(t *testing.T) {
	t.Parallel()
	s := new(Store)

	// If an MSP token hasn't been set, asserting against it should fail
	require.Nil(t, s.GetServiceProviderToken(""))
	require.Nil(t, s.GetServiceProviderToken("nope"))

	// a and b should both be present in token store
	tokens := []structs.ServiceProviderToken{{AccessorID: "first", SecretID: "a"}, {AccessorID: "second", SecretID: "b"}}
	s.UpdateServiceProviderTokens(tokens)

	first := s.GetServiceProviderToken("a")
	require.Equal(t, first, &tokens[0])

	second := s.GetServiceProviderToken("b")
	require.Equal(t, second, &tokens[1])

	require.Nil(t, s.GetServiceProviderToken("c"))

	// a and b should have been cleared in favor of c
	tokens = []structs.ServiceProviderToken{{AccessorID: "third", SecretID: "c"}}
	s.UpdateServiceProviderTokens(tokens)

	require.Nil(t, s.GetServiceProviderToken("a"))
	require.Nil(t, s.GetServiceProviderToken("b"))

	third := s.GetServiceProviderToken("c")
	require.Equal(t, third, &tokens[0])

	// the MSP token cannot be the empty string
	tokens = []structs.ServiceProviderToken{{AccessorID: "empty", SecretID: ""}}
	s.UpdateServiceProviderTokens(tokens)

	require.Nil(t, s.GetServiceProviderToken("a"))
	require.Nil(t, s.GetServiceProviderToken("b"))
	require.Nil(t, s.GetServiceProviderToken("c"))
	require.Nil(t, s.GetServiceProviderToken(""))

}
