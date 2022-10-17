//go:build consulent
// +build consulent

package snapshot

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/consul/authmethod/kubeauth"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/freeport"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/stretchr/testify/require"
	"gotest.tools/v3/env"
)

const (
	TestDefaultInitialManagementToken = "d545956f-fa7a-488d-8575-28c569ba90e0"
)

func TestAgent(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	s, err := testutil.NewTestServerConfigT(t, nil)
	require.NoError(t, err)

	// these need to happen before we can do much of anything
	s.WaitForLeader(t)
	s.WaitForSerfCheck(t)

	defer s.Stop()

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)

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
	agent, err := NewAgent(agentConfig, logger, client, clientConfig, librarian)
	require.NoError(t, err)

	// Run the agent in a goroutine so we can run checks in parallel.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error)
	go func() {
		errCh <- agent.Run(ctx)
	}()

	// Wait for snapshots to fill up the buffer.
	retry.Run(t, func(r *retry.R) {
		ids, err := librarian.List()
		require.NoError(r, err)
		require.Len(r, ids, 5)
	})

	// Stop the agent and make sure it doesn't exit with any errors.
	cancel()
	err = <-errCh
	require.NoError(t, err)
}

func TestAgent_TruncatedStream(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	s, err := testutil.NewTestServerConfigT(t, nil)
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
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
	t.Cleanup(srv.Close)

	// Wait until the server is actually listening.
	retry.Run(t, func(r *retry.R) {
		resp, err := srv.Client().Get(srv.URL + "/not-real")
		require.NoError(r, err)
		require.Equal(r, http.StatusNotFound, resp.StatusCode)
	})

	// Redirect the client
	clientConfig = api.DefaultConfig()
	clientConfig.Address = srv.Listener.Addr().String()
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
			agent, err := NewAgent(agentConfig, logger, client, nil, librarian)
			require.NoError(t, err)

			ctx := testutil.TestContext(t)

			// we're in one-shot mode so we will terminate without external assistance
			err = agent.Run(ctx)
			testutil.RequireErrorContains(t, err, "snapshot verification failed")
			testutil.RequireErrorContains(t, err, "EOF")
		})
	}
}

func TestAgent_Leader_Election(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	s, err := testutil.NewTestServerConfigT(t, nil)
	require.NoError(t, err)
	defer s.Stop()

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)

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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh1, errCh2 := make(chan error), make(chan error)
	go func() {
		agent, err := NewAgent(agentConfig, logger, client, clientConfig, l1)
		if err != nil {
			errCh1 <- err
			return
		}
		errCh1 <- agent.Run(ctx)
	}()
	go func() {
		agent, err := NewAgent(agentConfig, logger, client, clientConfig, l2)
		if err != nil {
			errCh2 <- err
			return
		}
		errCh2 <- agent.Run(ctx)
	}()

	// Make sure one of the agents is operational and fills up the buffer
	// and the other is standing by.
	retry.Run(t, func(r *retry.R) {
		ids1, err := l1.List()
		require.NoError(r, err)

		ids2, err := l2.List()
		require.NoError(r, err)

		// The leader agent should have a full set of IDs, and the
		// standby agent should have none.
		var leader SnapshotIDs
		var follower SnapshotIDs
		if len(ids1) > len(ids2) {
			leader = ids1
			follower = ids2
		} else {
			leader = ids2
			follower = ids1
		}

		require.Len(r, leader, 5)
		require.Len(r, follower, 0)
	})

	// Look for registered services and checks.
	services, err := client.Agent().Services()
	require.NoError(t, err)
	checks, err := client.Agent().Checks()
	require.NoError(t, err)
	var foundLeader, foundStandby bool
	for id := range services {
		if !strings.HasPrefix(id, "consul-snapshot:") {
			continue
		}

		_, hasAlive := checks[fmt.Sprintf("%s:agent-ttl", id)]
		_, hasLeader := checks[fmt.Sprintf("%s:snapshot-ttl", id)]
		foundLeader = foundLeader || (hasAlive && hasLeader)
		foundStandby = foundStandby || (hasAlive && !hasLeader)
	}
	require.True(t, foundLeader && foundStandby, "leader: %t, standby: %t", foundLeader, foundStandby)

	// Stop the agent and make sure it doesn't exit with any errors.
	cancel()
	err = <-errCh1
	require.NoError(t, err)
	err = <-errCh2
	require.NoError(t, err)
}

func TestAgentRotationDisabled(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	s, err := testutil.NewTestServerConfigT(t, nil)
	require.NoError(t, err)
	defer s.Stop()

	s.WaitForLeader(t)

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)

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
	agent, err := NewAgent(agentConfig, logger, client, clientConfig, librarian)
	require.NoError(t, err)

	// Run the agent in a goroutine so we can run checks in parallel.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error)
	go func() {
		errCh <- agent.Run(ctx)
	}()

	//Call snapshotAndRotate, and verify that it does not call the List method because we disabled rotation
	err = agent.snapshotAndRotate()
	require.NoError(t, err)
	require.False(t, librarian.listCalled, "List method on the librarian should not have been called because we disabled snapshot rotation")

	// Stop the agent and make sure it doesn't exit with any errors.
	cancel()
	require.NoError(t, <-errCh)
}

func TestAgent_LeaderTransfer(t *testing.T) {
	c1, s1 := makeServerAndClient(t, true)
	defer s1.Stop()

	c2, s2 := makeServerAndClient(t, false)
	defer s2.Stop()

	c3, s3 := makeServerAndClient(t, false)
	defer s3.Stop()

	s2.JoinLAN(t, s1.LANAddr)
	s3.JoinLAN(t, s1.LANAddr)

	s3.WaitForLeader(t)

	// Build a pair of agents, each with their own librarian.
	agentConfig := &AgentConfig{
		Interval:    10 * time.Millisecond,
		Retain:      5,
		Service:     "consul-snapshot",
		LockKey:     "consul-snapshot/lock",
		MaxFailures: 3,
		LockDelay:   50 * time.Millisecond,
	}
	logger := testutil.Logger(t)
	l1 := &testLibrarian{rotationEnabled: true}
	l2 := &testLibrarian{rotationEnabled: true}
	l3 := &testLibrarian{rotationEnabled: true}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error)

	a1, err := NewAgent(agentConfig, logger, c1, nil, l1)
	require.NoError(t, err)
	a2, err := NewAgent(agentConfig, logger, c2, nil, l2)
	require.NoError(t, err)
	a3, err := NewAgent(agentConfig, logger, c3, nil, l3)
	require.NoError(t, err)

	// Run each agent in a goroutine so we can run checks in parallel.
	go func() {
		errCh <- a1.Run(ctx)
	}()
	go func() {
		errCh <- a2.Run(ctx)
	}()
	go func() {
		errCh <- a3.Run(ctx)
	}()

	var (
		ldrClient *api.Client
		ldrAgent  *Agent
	)
	retry.Run(t, func(r *retry.R) {
		ids1, err := l1.List()
		require.NoError(r, err)
		ids2, err := l2.List()
		require.NoError(r, err)
		ids3, err := l3.List()
		require.NoError(r, err)

		var leader SnapshotIDs
		var follower1 SnapshotIDs
		var follower2 SnapshotIDs

		if len(ids1) > len(ids2) && len(ids1) > len(ids3) {
			leader = ids1
			follower1 = ids2
			follower2 = ids3
			ldrClient = c1
			ldrAgent = a1
		} else if len(ids2) > len(ids1) && len(ids2) > len(ids3) {
			leader = ids2
			follower1 = ids1
			follower2 = ids3
			ldrClient = c2
			ldrAgent = a2
		} else {
			leader = ids3
			follower1 = ids1
			follower2 = ids2
			ldrClient = c3
			ldrAgent = a3
		}

		require.Len(r, leader, 5)
		require.Len(r, follower1, 0)
		require.Len(r, follower2, 0)
	})

	retry.Run(t, func(r *retry.R) {
		// Verify snapshot check is present
		services, err := ldrClient.Agent().Services()
		require.NoError(t, err)
		checks, err := ldrClient.Agent().Checks()
		require.NoError(t, err)

		var hasSnapCheck bool

		for id := range services {
			if !strings.HasPrefix(id, "consul-snapshot:") {
				continue
			}
			_, hasSnapCheck = checks[fmt.Sprintf("%s:snapshot-ttl", id)]

			break
		}
		require.True(r, hasSnapCheck, "missing snapshotting check")
	})

	var entry *api.KVPair

	// Force a leadership transfer
	entry, _, err = ldrClient.KV().Get("consul-snapshot/lock", nil)
	require.NoError(t, err)
	require.NotEmpty(t, entry.Session, "no one holds lock anymore")
	_, err = ldrClient.Session().Destroy(entry.Session, nil)
	require.NoError(t, err)

	// Need to exceed default lock delay configured in the agent config above
	// Leadership will not be transferred before this elapses
	time.Sleep(50 * time.Millisecond)

	retry.Run(t, func(r *retry.R) {
		entry, _, err = ldrClient.KV().Get("consul-snapshot/lock", nil)
		require.NoError(r, err)
		require.NotEmpty(r, entry.Session, "lock has not been re-acquired: %+v", entry)
	})

	// Get the name of the agent with the session by looking at the session name
	sess, _, err := ldrClient.Session().Info(entry.Session, nil)
	require.NoError(t, err)

	var regained bool
	sid := fmt.Sprintf("consul-snapshot:%s", ldrAgent.id)
	if sess.Name == sid {
		regained = true
	}

	// ensure that either:
	// - leadership was regained and snapshot check is still present
	// - leadership was transferred and snapshot check was removed
	retry.Run(t, func(r *retry.R) {
		services, err := ldrClient.Agent().Services()
		require.NoError(r, err)
		checks, err := ldrClient.Agent().Checks()
		require.NoError(r, err)

		var hasSnapCheck bool

		for id := range services {
			if !strings.HasPrefix(id, "consul-snapshot:") {
				continue
			}
			_, hasSnapCheck = checks[fmt.Sprintf("%s:snapshot-ttl", id)]

			break
		}
		if hasSnapCheck && !regained {
			require.FailNow(r, "lost leadership, snapshotting check should have been removed")
		}
		if !hasSnapCheck && regained {
			require.FailNow(r, "regained leadership, snapshotting check should be present")
		}
	})

	// Stop the agent and make sure it doesn't exit with any errors.
	cancel()
	require.NoError(t, <-errCh)
}

func TestAgent_ConsulLicenseEnv(t *testing.T) {
	client := setupTestLicensedServer(t)

	// load the real license from the env
	lic := loadLicense(t)

	// the license could have originally come from either
	// of the two env vars. This ensures that we are testing
	// just the one.
	env.Patch(t, "CONSUL_LICENSE", lic)
	env.Patch(t, "CONSUL_LICENSE_PATH", "")

	runTestAgent(t, client, nil, func(a *Agent) {
		signed, builtin := a.licenseManager.SignedLicense()
		require.Equal(t, lic, signed)
		require.False(t, builtin)
	})
}

func TestAgent_ConsulLicensePathEnv(t *testing.T) {
	client := setupTestLicensedServer(t)

	// load the real license from the env
	lic, licensePath := moveLicenseToTempDir(t)

	// the license could have originally come from either
	// of the two env vars. This ensures that we are testing
	// just the one.
	env.Patch(t, "CONSUL_LICENSE", "")
	env.Patch(t, "CONSUL_LICENSE_PATH", licensePath)

	runTestAgent(t, client, nil, func(a *Agent) {
		signed, builtin := a.licenseManager.SignedLicense()
		require.Equal(t, lic, signed)
		require.False(t, builtin)
	})
}

func TestAgent_LicensePathConfig(t *testing.T) {
	client := setupTestLicensedServer(t)

	// load the real license from the env
	lic, licensePath := moveLicenseToTempDir(t)

	// the license could have originally come from either
	// of the two env vars. This ensures that we are testing
	// just the one.
	env.Patch(t, "CONSUL_LICENSE", "")
	env.Patch(t, "CONSUL_LICENSE_PATH", "")

	runTestAgent(t, client, func(cfg *AgentConfig) {
		cfg.LicensePath = licensePath
	}, func(a *Agent) {
		signed, builtin := a.licenseManager.SignedLicense()
		require.Equal(t, lic, signed)
		require.False(t, builtin)
	})
}

func TestAgent_RetrieveLicense(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test only applicable to builds without builtin licenses")
	}

	client := setupTestLicensedServer(t)

	// this is license the test server will serve out to the snapshot agent
	lic := loadLicense(t)

	// remove the license from the env so that
	// the agent must retrieve it from the server
	clearEnvLicense(t)

	// run the usual setup.
	runTestAgent(t, client, nil, func(a *Agent) {
		signed, builtin := a.licenseManager.SignedLicense()
		require.Equal(t, lic, signed)
		require.False(t, builtin)
	})
}

func TestAgent_RetrieveLicenseErrorWithoutAclToken(t *testing.T) {
	if licensemanager.BuiltinLicense {
		t.Skip("test only applicable to builds without builtin licenses")
	}

	s, err := testutil.NewTestServerConfigT(t, func(config *testutil.TestServerConfig) {
		config.ACL = testutil.TestACLs{
			Enabled: true,
			Tokens: testutil.TestTokens{
				InitialManagement: TestDefaultInitialManagementToken,
			},
		}
	})
	require.NoError(t, err)
	defer s.Stop()

	// these need to happen before we can do much of anything
	s.WaitForLeader(t)
	s.WaitForSerfCheck(t)

	// Don't set the API token for the client
	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)

	// this is license the test server will serve out to the snapshot agent
	loadLicense(t)

	// remove the license from the env so that
	// the agent must retrieve it from the server
	clearEnvLicense(t)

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
	agent, err := NewAgent(agentConfig, logger, client, clientConfig, librarian)
	require.NoError(t, err)

	// If the snapshot doesn't error out immediately checking for the license, something is wrong
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err = agent.Run(ctx)
	require.False(t, errors.Is(ctx.Err(), context.DeadlineExceeded))
	var statusErr api.StatusError
	require.ErrorAs(t, err, &statusErr)
	require.Equal(t, http.StatusForbidden, statusErr.Code)
}

func TestAgent_BuiltinLicense(t *testing.T) {
	if !licensemanager.BuiltinLicense {
		t.Skip("test only applicable to builds without builtin licenses")
	}

	client := setupTestLicensedServer(t)

	// remove the license from the env so that
	// the agent must retrieve it from the server
	clearEnvLicense(t)

	// run the usual setup.
	runTestAgent(t, client, nil, func(a *Agent) {
		_, builtin := a.licenseManager.SignedLicense()
		require.True(t, builtin)
	})
}

func TestAgent_AuthMethod(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	s, err := testutil.NewTestServerConfigT(t, func(c *testutil.TestServerConfig) {
		c.ACL = testutil.TestACLs{
			Enabled:       true,
			DefaultPolicy: "deny",
			Tokens: testutil.TestTokens{
				InitialManagement: TestDefaultInitialManagementToken,
			},
		}
	})
	require.NoError(t, err)
	defer s.Stop()

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)

	// Build a basic agent with a fake librarian.
	agentConfig := &AgentConfig{
		Interval:    10 * time.Millisecond,
		Retain:      5,
		Service:     "consul-snapshot",
		LockKey:     "consul-snapshot/lock",
		MaxFailures: 3,
		Login: LoginConfig{
			AuthMethod:  "test-auth-method",
			BearerToken: demoServiceAccountToken,
			Meta:        map[string]string{"component": "snapshot-agent"},
		},
	}
	logger := testutil.Logger(t)
	librarian := &testLibrarian{rotationEnabled: true}
	agent, err := NewAgent(agentConfig, logger, client, clientConfig, librarian)
	require.NoError(t, err)

	setupLoginWithK8sAuthMethod(t, clientConfig)

	// Run the agent in a goroutine so we can run checks in parallel.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error)
	go func() {
		errCh <- agent.Run(ctx)
	}()

	// Wait for snapshots to fill up the buffer.
	retry.Run(t, func(r *retry.R) {
		ids, err := librarian.List()
		require.NoError(r, err)
		require.Len(r, ids, 5)
	})

	// Stop the agent and make sure it doesn't exit with any errors.
	cancel()
	err = <-errCh
	require.NoError(t, err)

	// Check that we log out at shutdown
	tokens, _, err := client.ACL().TokenList(&api.QueryOptions{Token: TestDefaultInitialManagementToken})
	require.NoError(t, err)

	for _, token := range tokens {
		if strings.Contains(token.Description, "snapshot-agent") {
			t.Errorf("expected to not find any snapshot agent tokens: %s", token.Description)
		}
	}
}

func TestAgent_AuthMethod_RetriesWithDelayedConsulServers(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	ports := freeport.GetN(t, 8)
	var s *testutil.TestServer
	go func() {
		time.Sleep(1 * time.Second)
		var err error
		s, err = testutil.NewTestServerConfigT(t, func(c *testutil.TestServerConfig) {
			c.ACL = testutil.TestACLs{
				Enabled:       true,
				DefaultPolicy: "deny",
				Tokens: testutil.TestTokens{
					InitialManagement: TestDefaultInitialManagementToken,
				},
			}
			c.Ports = &testutil.TestPortConfig{
				DNS:     ports[0],
				HTTP:    ports[1],
				HTTPS:   ports[2],
				SerfLan: ports[3],
				SerfWan: ports[4],
				Server:  ports[5],
				GRPC:    ports[6],
				GRPCTLS: ports[7],
			}
		})
		require.NoError(t, err)
		s.WaitForLeader(t)
		clientConfig := api.DefaultConfig()
		clientConfig.Address = s.HTTPAddr
		clientConfig.HttpClient = s.HTTPClient
		setupLoginWithK8sAuthMethod(t, clientConfig)
	}()
	if s != nil {
		defer s.Stop()
	}

	clientConfig := api.DefaultConfig()
	clientConfig.Address = fmt.Sprintf("127.0.0.1:%d", ports[1])
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)

	// Build a basic agent with a fake librarian.
	agentConfig := &AgentConfig{
		Interval:    10 * time.Millisecond,
		Retain:      5,
		Service:     "consul-snapshot",
		LockKey:     "consul-snapshot/lock",
		MaxFailures: 3,
		Login: LoginConfig{
			AuthMethod:  "test-auth-method",
			BearerToken: demoServiceAccountToken,
			Meta:        map[string]string{"component": "snapshot-agent"},
		},
	}
	logger := testutil.Logger(t)
	librarian := &testLibrarian{rotationEnabled: true}
	agent, err := NewAgent(agentConfig, logger, client, clientConfig, librarian)
	require.NoError(t, err)

	// Run the agent in a goroutine so we can run checks in parallel.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error)
	go func() {
		errCh <- agent.Run(ctx)
	}()

	// Wait for snapshots to fill up the buffer.
	retry.Run(t, func(r *retry.R) {
		ids, err := librarian.List()
		require.NoError(r, err)
		require.Len(r, ids, 5)
	})

	// Stop the agent and make sure it doesn't exit with any errors.
	cancel()
	err = <-errCh
	require.NoError(t, err)

	// Check that we log out at shutdown
	tokens, _, err := client.ACL().TokenList(&api.QueryOptions{Token: TestDefaultInitialManagementToken})
	require.NoError(t, err)

	for _, token := range tokens {
		if strings.Contains(token.Description, "snapshot-agent") {
			t.Errorf("expected to not find any snapshot agent tokens: %s", token.Description)
		}
	}
}

func TestLoginParams_ReadsBearerTokenFile(t *testing.T) {
	bearerTokenFile, err := os.CreateTemp("", "")
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = os.Remove(bearerTokenFile.Name())
	})
	_, err = bearerTokenFile.WriteString("token")
	require.NoError(t, err)

	cfg := LoginConfig{
		AuthMethod:      "test",
		BearerTokenFile: bearerTokenFile.Name(),
	}
	aclLoginParams, err := cfg.LoginParams()
	require.NoError(t, err)
	require.Equal(t, "token", aclLoginParams.BearerToken)
}

func setupTestLicensedServer(t *testing.T) *api.Client {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	s, err := testutil.NewTestServerConfigT(t, func(config *testutil.TestServerConfig) {
		config.ACL = testutil.TestACLs{
			Enabled: true,
			Tokens: testutil.TestTokens{
				InitialManagement: TestDefaultInitialManagementToken,
			},
		}
	})
	require.NoError(t, err)

	// these need to happen before we can do much of anything
	s.WaitForLeader(t)
	s.WaitForSerfCheck(t)

	t.Cleanup(func() { s.Stop() })

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient
	clientConfig.Token = TestDefaultInitialManagementToken
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)
	return client
}

func runTestAgent(t *testing.T, client *api.Client, configUpdate func(*AgentConfig), validate func(*Agent)) {
	// Build a basic agent with a fake librarian.
	agentConfig := &AgentConfig{
		Interval:    10 * time.Millisecond,
		Retain:      5,
		Service:     "consul-snapshot",
		LockKey:     "consul-snapshot/lock",
		MaxFailures: 3,
		Token:       TestDefaultInitialManagementToken,
	}
	if configUpdate != nil {
		configUpdate(agentConfig)
	}

	logger := testutil.Logger(t)
	librarian := &testLibrarian{rotationEnabled: true}
	agent, err := NewAgent(agentConfig, logger, client, nil, librarian)
	require.NoError(t, err)

	// Run the agent in a goroutine so we can run checks in parallel.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error)
	go func() {
		errCh <- agent.Run(ctx)
	}()

	// Wait for snapshots to fill up the buffer.
	retry.Run(t, func(r *retry.R) {
		ids, err := librarian.List()
		require.NoError(r, err)
		require.Len(r, ids, 5)
	})

	if validate != nil {
		validate(agent)
	}

	// Stop the agent and make sure it doesn't exit with any errors.
	cancel()
	err = <-errCh
	require.NoError(t, err)
}

func makeServerAndClient(t *testing.T, bootstrap bool) (*api.Client, *testutil.TestServer) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	s, err := testutil.NewTestServerConfigT(t, func(c *testutil.TestServerConfig) {
		c.Bootstrap = bootstrap
	})
	require.NoError(t, err)

	clientConfig := api.DefaultConfig()
	clientConfig.Address = s.HTTPAddr
	clientConfig.HttpClient = s.HTTPClient

	c, err := api.NewClient(clientConfig)
	require.NoError(t, err)
	return c, s
}

func moveLicenseToTempDir(t *testing.T) (string, string) {
	dir := t.TempDir()
	licFile := filepath.Join(dir, "test.lic")

	signed := loadLicense(t)

	require.NoError(t, ioutil.WriteFile(licFile, []byte(signed), 0600))

	// clear the license from the env for the remainder of the test
	clearEnvLicense(t)

	return signed, licFile
}

// clearEnvLicense is used to unset all the environment variables
// containing the license. If you use this helper then your test
// CANNOT be parallelized as it will impact other test agents.
func clearEnvLicense(t *testing.T) {
	env.Patch(t, "CONSUL_LICENSE", "")
	env.Patch(t, "CONSUL_LICENSE_PATH", "")
}

func loadLicense(t *testing.T) string {
	// load the real license from the environment
	signed, err := licensemanager.LoadLicense("")
	require.NoError(t, err)
	return signed
}

func setupLoginWithK8sAuthMethod(t *testing.T, clientConfig *api.Config) {
	// Create a new client so we can use it for auth method set up.
	clientConfig.Token = TestDefaultInitialManagementToken
	client, err := api.NewClient(clientConfig)
	require.NoError(t, err)

	kubeAPIServer := kubeauth.StartTestAPIServer(t)
	kubeAPIServer.SetAllowedServiceAccount("default", "demo", "76091af4-4b56-11e9-ac4b-708b11801cbe", "", demoServiceAccountToken)
	kubeAPIServer.AuthorizeJWT(demoServiceAccountToken)
	t.Cleanup(kubeAPIServer.Stop)

	_, _, err = client.ACL().AuthMethodCreate(&api.ACLAuthMethod{
		Name: "test-auth-method",
		Type: "kubernetes",
		Config: map[string]interface{}{
			"Host":              kubeAPIServer.Addr(),
			"CACert":            kubeAPIServer.CACert(),
			"ServiceAccountJWT": demoServiceAccountToken,
		},
	}, nil)
	require.NoError(t, err)

	const snapshotPolicyRules = `acl = "write"
key "consul-snapshot/lock" {
   policy = "write"
}
session_prefix "" {
   policy = "write"
}
service "consul-snapshot" {
   policy = "write"
}`
	_, _, err = client.ACL().PolicyCreate(&api.ACLPolicy{
		Name:  "snapshot-agent-policy",
		Rules: snapshotPolicyRules,
	}, nil)
	require.NoError(t, err)

	_, _, err = client.ACL().RoleCreate(&api.ACLRole{
		Name: "snapshot-agent-role",
		Policies: []*api.ACLRolePolicyLink{
			{
				Name: "snapshot-agent-policy",
			},
		},
	}, nil)
	require.NoError(t, err)

	_, _, err = client.ACL().BindingRuleCreate(&api.ACLBindingRule{
		AuthMethod: "test-auth-method",
		Selector:   "serviceaccount.name==\"demo\"",
		BindName:   "snapshot-agent-role",
		BindType:   api.BindingRuleBindTypeRole,
	}, nil)
	require.NoError(t, err)
}

// K8s jwt token for default/demo service account
const demoServiceAccountToken = "eyJhbGciOiJSUzI1NiIsImtpZCI6IiJ9.eyJpc3MiOiJrdWJlcm5ldGVzL3NlcnZpY2VhY2NvdW50Iiwia3ViZXJuZXRlcy5pby9zZXJ2aWNlYWNjb3VudC9uYW1lc3BhY2UiOiJkZWZhdWx0Iiwia3ViZXJuZXRlcy5pby9zZXJ2aWNlYWNjb3VudC9zZWNyZXQubmFtZSI6ImRlbW8tdG9rZW4ta21iOW4iLCJrdWJlcm5ldGVzLmlvL3NlcnZpY2VhY2NvdW50L3NlcnZpY2UtYWNjb3VudC5uYW1lIjoiZGVtbyIsImt1YmVybmV0ZXMuaW8vc2VydmljZWFjY291bnQvc2VydmljZS1hY2NvdW50LnVpZCI6Ijc2MDkxYWY0LTRiNTYtMTFlOS1hYzRiLTcwOGIxMTgwMWNiZSIsInN1YiI6InN5c3RlbTpzZXJ2aWNlYWNjb3VudDpkZWZhdWx0OmRlbW8ifQ.ZiAHjijBAOsKdum0Aix6lgtkLkGo9_Tu87dWQ5Zfwnn3r2FejEWDAnftTft1MqqnMzivZ9Wyyki5ZjQRmTAtnMPJuHC-iivqY4Wh4S6QWCJ1SivBv5tMZR79t5t8mE7R1-OHwst46spru1pps9wt9jsA04d3LpV0eeKYgdPTVaQKklxTm397kIMUugA6yINIBQ3Rh8eQqBgNwEmL4iqyYubzHLVkGkoP9MJikFI05vfRiHtYr-piXz6JFDzXMQj9rW6xtMmrBSn79ChbyvC5nz-Nj2rJPnHsb_0rDUbmXY5PpnMhBpdSH-CbZ4j8jsiib6DtaGJhVZeEQ1GjsFAZwQ"
