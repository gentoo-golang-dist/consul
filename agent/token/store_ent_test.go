//go:build consulent
// +build consulent

package token

import (
	"testing"

	"github.com/hashicorp/consul/agent/structs"

	"github.com/stretchr/testify/require"
)

func TestStore_ServiceProviderToken(t *testing.T) {
	t.Parallel()
	s := new(Store)

	agentToken := "058794f8-eca0-4f60-85fe-1af1706cc8a0"
	require.True(t, s.UpdateAgentToken(agentToken, TokenSourceConfig))
	require.Equal(t, agentToken, s.AgentToken())

	// If an MSP token hasn't been set, asserting against it should fail
	require.Nil(t, s.GetServiceProviderToken(""))
	require.Nil(t, s.GetServiceProviderToken("nope"))

	// a and b should both be present in token store
	tokens := []structs.ServiceProviderToken{{AccessorID: "first", SecretID: "a"}, {AccessorID: "second", SecretID: "b"}}
	s.UpdateServiceProviderTokens(tokens)

	// The AgentToken should now return the first MSP token
	require.Equal(t, "a", s.AgentToken())

	first := s.GetServiceProviderToken("a")
	require.Equal(t, first, &tokens[0])

	second := s.GetServiceProviderToken("b")
	require.Equal(t, second, &tokens[1])

	require.Nil(t, s.GetServiceProviderToken("c"))

	// a and b should have been cleared in favor of c
	tokens = []structs.ServiceProviderToken{{AccessorID: "third", SecretID: "c"}}
	s.UpdateServiceProviderTokens(tokens)

	// The AgentToken should now return the new token
	require.Equal(t, "c", s.AgentToken())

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

	// the AgentToken should now return the real token
	require.Equal(t, agentToken, s.AgentToken())

}

func TestStore_ServiceProviderTokenNotify(t *testing.T) {
	// The main functionality of notifications is tested in the
	// shared tests. Therefore, this test is mainly to ensure
	// that notifications for both msp and the agent token are
	// fired when the MSP tokens are updated.
	t.Parallel()
	s := new(Store)

	agentNotifier := s.Notify(TokenKindAgent)
	require.NotNil(t, agentNotifier.Ch)

	mspNotifier := s.Notify(TokenKindMSP)
	require.NotNil(t, mspNotifier.Ch)

	s.UpdateServiceProviderTokens([]structs.ServiceProviderToken{
		{
			AccessorID: "2340ed83-31d9-4793-879b-74aa8c60c003",
			SecretID:   "a565a368-45d2-4a09-bfdc-c7f873d4f222",
		},
	})

	require.Len(t, agentNotifier.Ch, 1)
	require.Len(t, mspNotifier.Ch, 1)
}
