// +build consulent

package snapshot

import (
	"crypto/rand"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/stretchr/testify/require"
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
	logger := testutil.Logger(t)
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

func TestAgent_TruncatedStream(t *testing.T) {
	s, err := testutil.NewTestServerT(t)
	require.NoError(t, err)
	defer s.Stop()

	// these need to happen before we can do much of anything
	s.WaitForLeader(t)
	s.WaitForSerfCheck(t)

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)

	// Seed it with 64K of random data just so we have something to work with.
	{
		blob := make([]byte, 64*1024)
		_, err := rand.Read(blob)
		require.NoError(t, err)

		_, err = client.KV().Put(&api.KVPair{Key: "blob", Value: blob}, nil)
		require.NoError(t, err)
	}

	// Do a manual snapshot so we can send back roughly reasonable data.
	var inputData []byte
	{
		rc, _, err := client.Snapshot().Save(nil)
		require.NoError(t, err)
		defer rc.Close()

		inputData, err = ioutil.ReadAll(rc)
		require.NoError(t, err)
	}

	var fakeResult atomic.Value

	// Run a fake webserver to pretend to be the snapshot API.
	consulURL, _ := url.Parse("http://" + s.HTTPAddr)
	proxy := httputil.NewSingleHostReverseProxy(consulURL)
	fakeAddr := lib.StartTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/snapshot" {
			proxy.ServeHTTP(w, req) // pass through remainder so the agent still functions
			return
		}
		if req.Method != "GET" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		raw := fakeResult.Load()
		if raw == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}

		data := raw.([]byte)
		_, _ = w.Write(data)
	}))

	// Redirect the client
	clientConfig = api.DefaultConfig()
	clientConfig.Address = fakeAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err = api.NewClient(clientConfig)
	require.NoError(t, err)

	for _, removeBytes := range []int{200, 16, 8, 4, 2, 1} {
		t.Run(fmt.Sprintf("truncate %d bytes from end", removeBytes), func(t *testing.T) {
			// Lop off part of the end.
			data := inputData[0 : len(inputData)-removeBytes]

			fakeResult.Store(data)

			//
			// Build a basic agent with a fake librarian.
			agentConfig := &AgentConfig{
				Interval:    0, // run once
				Retain:      5,
				Service:     "consul-snapshot",
				LockKey:     "consul-snapshot/lock",
				MaxFailures: 3,
			}
			logger := testutil.Logger(t)
			librarian := &testLibrarian{rotationEnabled: false} // disable rotation
			agent, err := NewAgent(agentConfig, logger, client, librarian)
			require.NoError(t, err)

			// Run the agent in a goroutine so we can run checks in parallel.
			shutdownCh := make(chan struct{})
			errCh := make(chan error)
			go func() {
				errCh <- agent.Run(shutdownCh)
			}()

			// Stop the agent and make sure it doesn't exit with any errors.
			close(shutdownCh)
			err = <-errCh
			requireErrorContains(t, err, "snapshot verification failed")
			requireErrorContains(t, err, "EOF")
		})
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
	logger := testutil.Logger(t)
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
	logger := testutil.Logger(t)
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

func requireErrorContains(t *testing.T, err error, expectedErrorMessage string) {
	t.Helper()
	if err == nil {
		t.Fatal("An error is expected but got nil.")
	}
	if !strings.Contains(err.Error(), expectedErrorMessage) {
		t.Fatalf("unexpected error: %v", err)
	}
}
