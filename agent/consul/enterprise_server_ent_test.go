//go:build consulent

package consul

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	licensing "github.com/hashicorp/go-licensing/v3"
	"github.com/hashicorp/serf/coordinate"
	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul-licensing/license"
	msgpackrpc "github.com/hashicorp/consul-net-rpc/net-rpc-msgpackrpc"
	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/router"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbnamespace"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	"github.com/hashicorp/consul/testrpc"
	"github.com/hashicorp/consul/types"
)

func newDefaultDepsEnterprise(t testutil.TestingTB, logger hclog.Logger, c *Config) EnterpriseDeps {
	t.Helper()

	licenseStr, err := licensemanager.LoadLicense("")
	require.NoError(t, err)

	var (
		additionalKey ed25519.PublicKey
	)

	if licenseStr == "" {
		additionalKey, licenseStr = generateEphemeralTestLicense(t)
	}

	mgr, err := licensemanager.New(logger, &licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		BuildDate:               time.Date(2000, 1, 1, 0, 0, 1, 0, time.UTC),
		AdditionalPublicKey:     additionalKey,
	})

	require.NoError(t, err)

	_, err = mgr.Configure(licenseStr, nil, nil)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go mgr.Run(ctx)

	return EnterpriseDeps{
		LicenseManager: mgr,
	}
}

func generateEphemeralTestLicense(t testutil.TestingTB) (ed25519.PublicKey, string) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	now := time.Now()
	lic := &licensing.License{
		LicenseID:      "test-license-id",
		CustomerID:     "test-customer-id",
		IssueTime:      now,
		StartTime:      now,
		ExpirationTime: now.Add(24 * time.Hour),
		Product:        "consul",
		InstallationID: "*",
		Flags: map[string]interface{}{
			"modules": []string{"enterprise-standard"},
		},
	}

	signed, err := lic.SignedString(privateKey)
	require.NoError(t, err)

	return publicKey, signed
}

type MockCluster struct {
	members []serf.Member
}

func (c *MockCluster) NumNodes() int {
	return len(c.members)
}

func (c *MockCluster) Members() []serf.Member {
	return c.members
}

func (c *MockCluster) GetCoordinate() (*coordinate.Coordinate, error) {
	return nil, nil
}

func (c *MockCluster) GetCachedCoordinate(name string) (*coordinate.Coordinate, bool) {
	return nil, true
}

type MockPinger struct{}

func (*MockPinger) Ping(_ string, _ string, _ net.Addr) (bool, error) {
	return true, nil
}

func TestEntServer_canMultiplex(t *testing.T) {
	s := Server{config: &Config{Datacenter: "dc1"}}
	s.router = router.NewRouter(nil, "dc1", "s1", nil)
	cluster := &MockCluster{members: []serf.Member{
		{Tags: map[string]string{"role": "consul", "dc": "dc2", "build": "1.7.2", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.1")},
		{Tags: map[string]string{"role": "consul", "dc": "dc3", "build": "1.7.3", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.2")},
		{Tags: map[string]string{"role": "consul", "dc": "dc2", "build": "1.7.3", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.2")},
		{Tags: map[string]string{"role": "consul", "dc": "dc1", "build": "1.7.3", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.2")},
		{Tags: map[string]string{"role": "consul", "dc": "dc1", "build": "1.7.3", "vsn": "2", "port": "8300"}, Addr: net.ParseIP("127.0.0.3")},
	}}
	s.router.AddArea("area-id", cluster, &MockPinger{})

	require.False(t, s.canMultiplex("dc1", "127.0.0.1:1"))
	require.False(t, s.canMultiplex("dc2", "127.0.0.1:1"))
	require.False(t, s.canMultiplex("dc2", "127.0.0.1:8300"))
	require.True(t, s.canMultiplex("dc2", "127.0.0.2:8300"))
	require.True(t, s.canMultiplex("dc2", "127.0.0.2:8300"))
	require.True(t, s.canMultiplex("dc1", "127.0.0.3:8300"))
}

func TestAgent_HandleEnterpriseLeave(t *testing.T) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}

	maybeSkipEntTest(t)
	dir1, s1 := testServer(t)
	defer os.RemoveAll(dir1)
	defer s1.Shutdown()

	dir2, s2 := testServerDCBootstrap(t, "dc1", false)
	defer os.RemoveAll(dir2)
	defer s2.Shutdown()

	dir3, s3 := testServerDCBootstrap(t, "dc1", false)
	defer os.RemoveAll(dir3)
	defer s3.Shutdown()

	testrpc.WaitForLeader(t, s1.RPC, "dc1")
	joinLAN(t, s2, s1)
	joinLAN(t, s3, s1)
	retry.Run(t, func(r *retry.R) {
		r.Check(wantPeers(s1, 3))
		r.Check(wantPeers(s2, 3))
		r.Check(wantPeers(s3, 3))
	})

	req := structs.AreaRequest{
		Datacenter: "dc1",
		Op:         structs.AreaCreate,
		Area: &structs.Area{
			PeerDatacenter: "dc2",
		},
	}

	codec := rpcClient(t, s1)
	defer codec.Close()
	var id types.AreaID
	if err := msgpackrpc.CallWithCodec(codec, "Operator.AreaApply", &req, &id); err != nil {
		t.Fatalf("err: %v", err)
	}

	retry.Run(t, func(r *retry.R) {
		cluster, ok := s1.gossipNetwork.GetArea(id)
		if !ok {
			r.Fatal("no cluster")
		}
		if cluster.NumNodes() != 3 {
			r.Fatal("not 3 members")
		}
	})

	if err := s2.Leave(); err != nil {
		t.Fatal("leave failed: ", err)
	}

	retry.Run(t, func(r *retry.R) {
		cluster, ok := s1.gossipNetwork.GetArea(id)
		if !ok {
			r.Fatal("no cluster")
		}
		for _, m := range cluster.Members() {
			if m.Name == s2.config.NodeName+".dc1" && m.Status != serf.StatusLeft {
				r.Fatal("status should be left")
			}
		}
	})
}

func TestValidateEnterpriseRequest(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	now := time.Now()

	withoutNamespaces := &licensing.License{
		LicenseID:      "c1798f17-9634-481b-9d23-481fb324847c",
		CustomerID:     "1dd456a3-30cb-4c40-9949-dd96ba568a8e",
		IssueTime:      now,
		StartTime:      now,
		ExpirationTime: now.Add(30 * time.Second),
		Product:        "consul",
		InstallationID: "*",
		Flags: map[string]interface{}{
			"modules": []string{
				"global-visibility-routing-scale",
			},
		},
	}

	withoutNamespacesSigned, err := withoutNamespaces.SignedString(privateKey)
	require.NoError(t, err)

	withNamespaces := &licensing.License{
		LicenseID:      "c1798f17-9634-481b-9d23-481fb324847c",
		CustomerID:     "1dd456a3-30cb-4c40-9949-dd96ba568a8e",
		IssueTime:      now,
		StartTime:      now,
		ExpirationTime: now.Add(30 * time.Second),
		Product:        "consul",
		InstallationID: "*",
		Flags: map[string]interface{}{
			"modules": []string{
				"global-visibility-routing-scale",
				"governance-policy",
			},
		},
	}

	withNamespacesSigned, err := withNamespaces.SignedString(privateKey)
	require.NoError(t, err)

	licenseConfig := licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		AdditionalPublicKey:     publicKey,
	}

	mgr, err := licensemanager.New(hclog.NewNullLogger(), &licenseConfig)
	require.NoError(t, err)
	_, err = mgr.Configure(withoutNamespacesSigned, nil, nil)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		mgr.Run(ctx)
	}()

	srv := Server{
		EnterpriseServer: EnterpriseServer{
			licenseManager: mgr,
		},
	}

	_, err = mgr.SetLicense(withoutNamespacesSigned)
	require.NoError(t, err)

	retry.Run(t, func(r *retry.R) {
		require.Zero(r, mgr.Features()&license.FeatureNamespaces)
	})

	require.NoError(t, srv.validateEnterpriseRequest(&acl.EnterpriseMeta{Namespace: pbnamespace.DefaultName}, true))
	require.NoError(t, srv.validateEnterpriseRequest(&acl.EnterpriseMeta{Namespace: pbnamespace.WildcardName}, true))
	require.Error(t, srv.validateEnterpriseRequest(&acl.EnterpriseMeta{Namespace: "foo"}, true))

	_, err = mgr.SetLicense(withNamespacesSigned)
	require.NoError(t, err)
	retry.Run(t, func(r *retry.R) {
		require.Equal(r, license.FeatureNamespaces, mgr.Features()&license.FeatureNamespaces)
	})

	require.NoError(t, srv.validateEnterpriseRequest(&acl.EnterpriseMeta{Namespace: pbnamespace.DefaultName}, true))
	require.NoError(t, srv.validateEnterpriseRequest(&acl.EnterpriseMeta{Namespace: pbnamespace.WildcardName}, true))
	require.NoError(t, srv.validateEnterpriseRequest(&acl.EnterpriseMeta{Namespace: "foo"}, true))
}
