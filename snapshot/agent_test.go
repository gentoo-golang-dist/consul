// +build consulent

package snapshot

import (
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
)

func TestAgent(t *testing.T) {
	s, err := testutil.NewTestServerT(t)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// these need to happen before we can do much of anything
	s.WaitForLeader(t)
	s.WaitForSerfCheck(t)

	defer s.Stop()

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Build a basic agent with a fake librarian.
	agentConfig := &AgentConfig{
		Interval:    10 * time.Millisecond,
		Retain:      5,
		Service:     "consul-snapshot",
		LockKey:     "consul-snapshot/lock",
		MaxFailures: 3,
	}
	logger := log.New(os.Stderr, "", 0)
	librarian := &testLibrarian{rotationEnabled: true}
	agent, err := NewAgent(agentConfig, logger, client, librarian)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Run the agent in a goroutine so we can run checks in parallel.
	shutdownCh := make(chan struct{})
	errCh := make(chan error)
	go func() {
		errCh <- agent.Run(shutdownCh)
	}()

	// Wait for snapshots to fill up the buffer.
	retry.Run(t, func(r *retry.R) {
		ids, err := librarian.List()
		if err != nil {
			r.Fatal(err)
		}
		if got, want := len(ids), 5; got != want {
			r.Fatalf("got %d want %d", got, want)
		}
	})

	// Stop the agent and make sure it doesn't exit with any errors.
	close(shutdownCh)
	if err := <-errCh; err != nil {
		t.Fatalf("err: %v", err)
	}
}

func TestAgent_Leader_Election(t *testing.T) {
	s, err := testutil.NewTestServerT(t)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer s.Stop()

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Build a pair of agents, each with their own librarian.
	agentConfig := &AgentConfig{
		Interval:    10 * time.Millisecond,
		Retain:      5,
		Service:     "consul-snapshot",
		LockKey:     "consul-snapshot/lock",
		MaxFailures: 3,
	}
	logger := log.New(os.Stderr, "", 0)
	l1 := &testLibrarian{rotationEnabled: true}
	l2 := &testLibrarian{rotationEnabled: true}

	// Run each agent in a goroutine so we can run checks in parallel.
	shutdownCh := make(chan struct{})
	errCh1, errCh2 := make(chan error), make(chan error)
	go func() {
		agent, err := NewAgent(agentConfig, logger, client, l1)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		errCh1 <- agent.Run(shutdownCh)
	}()
	go func() {
		agent, err := NewAgent(agentConfig, logger, client, l2)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		errCh2 <- agent.Run(shutdownCh)
	}()

	// Make sure one of the agents is operational and fills up the buffer
	// and the other is standing by.
	retry.Run(t, func(r *retry.R) {
		ids1, err := l1.List()
		if err != nil {
			r.Fatal(err)
		}

		ids2, err := l2.List()
		if err != nil {
			r.Fatal(err)
		}

		// The leader agent should have a full set of IDs, and the
		// standby agent should have none.
		n1, n2 := len(ids1), len(ids2)
		if n1 == 5 && n2 == 0 || n1 == 0 && n2 == 5 {
			return
		}
		r.Fatal("agents are not in correct configuration")
	})

	// Look for registered services and checks.
	services, err := client.Agent().Services()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	checks, err := client.Agent().Checks()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	var foundLeader, foundStandby bool
	for id, _ := range services {
		if !strings.HasPrefix(id, "consul-snapshot:") {
			continue
		}

		_, hasAlive := checks[fmt.Sprintf("%s:agent-ttl", id)]
		_, hasLeader := checks[fmt.Sprintf("%s:snapshot-ttl", id)]
		foundLeader = foundLeader || (hasAlive && hasLeader)
		foundStandby = foundStandby || (hasAlive && !hasLeader)
	}
	if !foundLeader || !foundStandby {
		t.Fatalf("bad: %v %v", foundLeader, foundStandby)
	}

	// Stop the agent and make sure it doesn't exit with any errors.
	close(shutdownCh)
	if err := <-errCh1; err != nil {
		t.Fatalf("err: %v", err)
	}
	if err := <-errCh2; err != nil {
		t.Fatalf("err: %v", err)
	}
}

func TestAgentRotationDisabled(t *testing.T) {
	s, err := testutil.NewTestServerT(t)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer s.Stop()

	s.WaitForLeader(t)

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Build a basic agent with a fake librarian.
	agentConfig := &AgentConfig{
		Interval:    10 * time.Millisecond,
		Retain:      5,
		Service:     "consul-snapshot",
		LockKey:     "consul-snapshot/lock",
		MaxFailures: 3,
	}
	logger := log.New(os.Stderr, "", 0)
	librarian := &testLibrarian{rotationEnabled: false}
	agent, err := NewAgent(agentConfig, logger, client, librarian)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Run the agent in a goroutine so we can run checks in parallel.
	shutdownCh := make(chan struct{})
	errCh := make(chan error)
	go func() {
		errCh <- agent.Run(shutdownCh)
	}()

	//Call snapshotAndRotate, and verify that it does not call the List method because we disabled rotation
	err = agent.snapshotAndRotate()
	if err != nil {
		t.Fatalf("Unexpected error in snapshotAndRotate %v", err)
	}
	if librarian.listCalled {
		t.Fatal("List method on the librarian should not have been called because we disabled snapshot rotation")
	}

	// Stop the agent and make sure it doesn't exit with any errors.
	close(shutdownCh)
	if err := <-errCh; err != nil {
		t.Fatalf("err: %v", err)
	}
}
