package snapshot

import (
	"log"
	"os"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testutil"
)

func TestAgent(t *testing.T) {
	s := testutil.NewTestServer(t)
	defer s.Stop()

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HttpClient
	client, err := api.NewClient(clientConfig)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	agentConfig := &AgentConfig{
		Service: "consul-snapshot",
	}
	logger := log.New(os.Stderr, "", 0)
	librarian := &testLibrarian{}
	agent, err := NewAgent(agentConfig, logger, client, librarian)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	shutdownCh := make(chan struct{})
	if err := agent.Run(shutdownCh); err != nil {
		t.Fatalf("err: %v", err)
	}
}
