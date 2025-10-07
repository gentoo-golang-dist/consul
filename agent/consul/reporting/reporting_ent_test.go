//go:build consulent

package reporting

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"strings"

	"github.com/hashicorp/consul/agent/consul/reporting/reportingmock"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	csnap "github.com/hashicorp/go-census/v2/snapshot"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-licensing/v3"
	memdb "github.com/hashicorp/go-memdb"
	"github.com/hashicorp/go-retryablehttp"
	mock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	TestProcessID         = "01GY641JC86Z5AS62CRRYXE8NB"
	AutoReportingEnabled  = true
	AutoReportingDisabled = false
	TestClusterID         = "test-consul-cluster"
)

func mockLicenseManager(t *testing.T) *licensemanager.LicenseManager {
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

	licenseConfig := licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Second * 30,
		AdditionalPublicKey:     publicKey,
	}

	mgr, err := licensemanager.New(hclog.NewNullLogger(), &licenseConfig)
	require.NoError(t, err)
	_, err = mgr.Configure(withoutNamespacesSigned, nil, nil)
	require.NoError(t, err)

	return mgr
}

func Test_LicenseManager_NotSet(t *testing.T) {
	rm := NewReportingManager(hclog.NewNullLogger(), TestClusterID, AutoReportingEnabled, EntDeps{}, reportingmock.NewServerDelegate(t), reportingmock.NewStateDelegate(t), DefaultSnapshotRetention)

	require.Nil(t, rm)
}

func Test_StartReportingAgent_NonLeader(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.On("IsLeader").Return(false).Once()
	mockState := reportingmock.NewStateDelegate(t)

	rm := NewReportingManager(hclog.NewNullLogger(), TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState, DefaultSnapshotRetention)
	require.NotNil(t, rm)
	rm.ConfigureInitialMetricsBootstrap(0, 0)

	err := rm.StartReportingAgent()
	require.NoError(t, err)
	require.Nil(t, rm.CAgent)
}

func Test_StartReportingAgent_Leader(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.On("IsLeader").Return(true).Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).Return(TestProcessID, nil).Once()
	mockState := reportingmock.NewStateDelegate(t)

	rm := NewReportingManager(hclog.NewNullLogger(), TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState, DefaultSnapshotRetention)
	require.NotNil(t, rm)
	rm.ConfigureInitialMetricsBootstrap(0, 0)
	mockState.On("NodeUsage").Return(uint64(1), state.NodeUsage{Nodes: 5}, nil).Maybe()
	mockState.On("ServiceUsage", mock.Anything, false).Return(uint64(1), structs.ServiceUsage{BillableServiceInstances: 10}, nil).Maybe()

	err := rm.StartReportingAgent()
	require.NoError(t, err)
	require.NotNil(t, rm.CAgent)
	require.NotEmpty(t, rm.customerID)
	rm.StopReportingAgent()
}

func Test_StartReportingAgent_GetSystemMetadata_Failed(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.On("IsLeader").Return(true).Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).Return(TestProcessID, errors.New("failed to fetch process id")).Once()
	mockState := reportingmock.NewStateDelegate(t)

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLM}, mockServer, mockState, DefaultSnapshotRetention)
	require.NotNil(t, rm)
	rm.ConfigureInitialMetricsBootstrap(0, 0)

	err := rm.StartReportingAgent()
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to fetch process id")
	require.Nil(t, rm.CAgent)
}

func Test_StartReportingAgent_SetSystemMetadataKey_Failed(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.On("IsLeader").Return(true).Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).Return("", nil).Once()
	mockServer.On("SetSystemMetadataKey", SystemMetadataReportingProcessID, mock.Anything).
		Return(errors.New("failed to set process id")).
		Once()
	mockState := reportingmock.NewStateDelegate(t)

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLM}, mockServer, mockState, DefaultSnapshotRetention)
	require.NotNil(t, rm)
	rm.ConfigureInitialMetricsBootstrap(0, 0)

	err := rm.StartReportingAgent()
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to set process id")
	require.Nil(t, rm.CAgent)
}

func Test_StartReportingAgent_New_ProcessID(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.On("IsLeader").Return(true).Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).Return("", nil).Once()
	mockServer.On("SetSystemMetadataKey", SystemMetadataReportingProcessID, mock.AnythingOfType("string")).
		Return(nil).
		Once()
	mockState := reportingmock.NewStateDelegate(t)

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLM}, mockServer, mockState, DefaultSnapshotRetention)
	require.NotNil(t, rm)
	rm.ConfigureInitialMetricsBootstrap(0, 0)
	mockState.On("NodeUsage").Return(uint64(1), state.NodeUsage{Nodes: 5}, nil).Maybe()
	mockState.On("ServiceUsage", mock.Anything, false).Return(uint64(1), structs.ServiceUsage{BillableServiceInstances: 10}, nil).Maybe()

	err := rm.StartReportingAgent()
	require.NoError(t, err)

	require.NotNil(t, rm.CAgent)
	require.NotEmpty(t, rm.CAgent.ProcessID)
}

func Test_StartReportingAgent_Use_Existing_ProcessID(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.On("IsLeader").Return(true).Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).Return(TestProcessID, nil).Once()

	mockState := reportingmock.NewStateDelegate(t)

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLM}, mockServer, mockState, DefaultSnapshotRetention)
	require.NotNil(t, rm)
	rm.ConfigureInitialMetricsBootstrap(0, 0)
	mockState.On("NodeUsage").Return(uint64(1), state.NodeUsage{Nodes: 5}, nil).Maybe()
	mockState.On("ServiceUsage", mock.Anything, false).Return(uint64(1), structs.ServiceUsage{BillableServiceInstances: 10}, nil).Maybe()
	err := rm.StartReportingAgent()
	require.NoError(t, err)

	require.NotNil(t, rm.CAgent)
	require.NotEmpty(t, rm.CAgent.ProcessID)
}

func Test_StartReportingAgent_InitialMetricsRetriesUntilSuccess(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.On("IsLeader").Return(true).Maybe()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).Return(TestProcessID, nil).Once()

	mockState := reportingmock.NewStateDelegate(t)
	mockState.On("NodeUsage").Return(uint64(0), state.NodeUsage{}, errors.New("state not ready")).Once()
	mockState.On("NodeUsage").Return(uint64(1), state.NodeUsage{Nodes: 3}, nil).Maybe()
	mockState.On("ServiceUsage", mock.Anything, false).Return(uint64(1), structs.ServiceUsage{BillableServiceInstances: 7}, nil).Once()

	rm := NewReportingManager(hclog.NewNullLogger(), TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState, DefaultSnapshotRetention)
	require.NotNil(t, rm)
	rm.ConfigureInitialMetricsBootstrap(200*time.Millisecond, 10*time.Millisecond)

	err := rm.StartReportingAgent()
	require.NoError(t, err)
	require.NotNil(t, rm.CAgent)

	retry.Run(t, func(r *retry.R) {
		nodes, err := rm.CAgent.Read(BillableNodes)
		require.NoError(r, err)
		require.Equal(r, float64(3), nodes)

		services, err := rm.CAgent.Read(BillableServiceInstances)
		require.NoError(r, err)
		require.Equal(r, float64(7), services)
	})
}

func Test_ParseReportingConfigEnvVar(t *testing.T) {
	type testCase struct {
		envVar   string
		expected *bool
	}

	cases := map[string]testCase{
		"env_var_not_set": {
			expected: nil,
		},
		"env_var_set_true": {
			envVar:   "true",
			expected: new(bool),
		},
		"env_var_set_false": {
			envVar: "false",
			expected: func() *bool {
				v := true
				return &v
			}(),
		},
		"env_var_invalid_defaults_to_false": {
			envVar:   "test",
			expected: nil,
		},
		"env_var_set_0_treated_as_false": {
			envVar: "0",
			expected: func() *bool {
				v := true
				return &v
			}(),
		},
		"env_var_set_1_treated_as_true": {
			envVar:   "1",
			expected: new(bool),
		},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, os.Setenv(OptOutLicenseReportingEnvVar, tcase.envVar))
			actual := ParseReportingConfigEnvVar()
			require.Equal(t, tcase.expected, actual)
		})
	}
}

func Test_writeMetrics(t *testing.T) {
	testCases := []struct {
		name             string
		numberOfNodes    int
		numberOfServices int
	}{
		{
			name:             "integer values",
			numberOfNodes:    1,
			numberOfServices: 3,
		},
		{
			name: "not a leader",
		},
		{
			name:             "zero values",
			numberOfNodes:    0,
			numberOfServices: 0,
		},
		{
			name:             "negative values",
			numberOfNodes:    -1,
			numberOfServices: -1,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockServer := reportingmock.NewServerDelegate(t)
			mockServer.On("IsLeader").Return(true).Times(2)
			mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).Return(TestProcessID, nil).Once()

			mockState := reportingmock.NewStateDelegate(t)

			mockState.On("NodeUsage").
				Return(uint64(1), state.NodeUsage{
					Nodes: tc.numberOfNodes,
				}, nil).
				Once()
			mockState.On("ServiceUsage", memdb.WatchSet(nil), false).
				Return(uint64(1), structs.ServiceUsage{
					BillableServiceInstances: tc.numberOfServices,
				}, nil).
				Once()

			rm := NewReportingManager(hclog.NewNullLogger(), TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState, DefaultSnapshotRetention)
			require.NotNil(t, rm)
			rm.ConfigureInitialMetricsBootstrap(0, 0)

			require.NotNil(t, rm.tickerInterval)

			err := rm.StartReportingAgent()
			require.NoError(t, err)
			require.NotNil(t, rm.CAgent)
			require.NotEmpty(t, rm.CAgent.ProcessID)

			err = rm.writeMetrics()
			require.NoError(t, err)

			// check we get back what we wrote
			numberOfNodes, err := rm.CAgent.Read(BillableNodes)
			require.NoError(t, err)
			require.Equal(t, float64(tc.numberOfNodes), numberOfNodes)

			// check we get back what we wrote
			numberOfServiceInstances, err := rm.CAgent.Read(BillableServiceInstances)
			require.NoError(t, err)
			require.Equal(t, float64(tc.numberOfServices), numberOfServiceInstances)
		})
	}
}

func Test_writeMetrics_state_store_exception(t *testing.T) {
	testCases := []struct {
		name                  string
		nodeUsageError        error
		serviceInstancesError error
	}{
		{
			name:           "node usage state store exception",
			nodeUsageError: errors.New("cannot read data"),
		},
		{
			name:                  "service instances state store exception",
			serviceInstancesError: errors.New("cannot read data"),
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockServer := reportingmock.NewServerDelegate(t)
			mockServer.On("IsLeader").Return(true).Times(2)
			mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).
				Return(TestProcessID, nil).Once()

			mockState := reportingmock.NewStateDelegate(t)
			if tc.nodeUsageError != nil {
				mockState.On("NodeUsage").
					Return(uint64(1), state.NodeUsage{
						Nodes: 0,
					}, tc.nodeUsageError).
					Once()
			} else {
				mockState.On("NodeUsage").
					Return(uint64(1), state.NodeUsage{
						Nodes: 1,
					}, nil).
					Once()
			}
			if tc.serviceInstancesError != nil {
				mockState.On("ServiceUsage", mock.Anything, false).
					Return(uint64(1), structs.ServiceUsage{
						BillableServiceInstances: 0,
					}, tc.serviceInstancesError).
					Once()
			}

			rm := NewReportingManager(hclog.NewNullLogger(), TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState, DefaultSnapshotRetention)
			require.NotNil(t, rm)
			rm.ConfigureInitialMetricsBootstrap(0, 0)

			require.NotNil(t, rm.tickerInterval)

			err := rm.StartReportingAgent()
			require.NoError(t, err)
			require.NotNil(t, rm.CAgent)
			require.NotEmpty(t, rm.CAgent.ProcessID)

			err = rm.writeMetrics()
			require.Error(t, err)

			mockServer.AssertExpectations(t)
			mockState.AssertExpectations(t)
		})
	}
}

func Test_RunManualCensusSnapshot(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.On("IsLeader").Return(true).Maybe()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).Return(TestProcessID, nil).Once()
	mockState := reportingmock.NewStateDelegate(t)
	mockState.On("NodeUsage").Return(uint64(1), state.NodeUsage{Nodes: 5}, nil).Maybe()
	mockState.On("ServiceUsage", mock.Anything, false).Return(uint64(1), structs.ServiceUsage{BillableServiceInstances: 10}, nil).Maybe()

	rm := NewReportingManager(hclog.NewNullLogger(), TestClusterID, AutoReportingEnabled, EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState, DefaultSnapshotRetention)
	require.NotNil(t, rm)
	rm.ConfigureInitialMetricsBootstrap(0, 0)

	err := rm.StartReportingAgent()
	require.NoError(t, err)
	require.NotNil(t, rm.CAgent)

	var actions []api.CensusOp
	mockServer.On("ApplyCensusRequest", mock.AnythingOfType("*structs.CensusRequest")).Run(func(args mock.Arguments) {
		req := args.Get(0).(*structs.CensusRequest)
		actions = append(actions, req.Action)
		switch len(actions) {
		case 1:
			require.Equal(t, api.CensusPut, req.Action)
			require.NotEmpty(t, req.ID)
			require.NotZero(t, req.TS)
			require.NotEmpty(t, req.Data)
		case 2:
			require.Equal(t, api.CensusPrune, req.Action)
			require.False(t, req.Cutoff.IsZero())
		default:
			require.Failf(t, "unexpected census action", "action=%v", req.Action)
		}
	}).Return(nil).Twice()

	err = rm.RunManualCensusSnapshot()
	require.NoError(t, err)
	require.Equal(t, []api.CensusOp{api.CensusPut, api.CensusPrune}, actions)

	require.NoError(t, rm.StopReportingAgent())
}

func TestReportingManager_ListAllSnapshots(t *testing.T) {
	logger := hclog.NewNullLogger()
	stateMock := new(reportingmock.StateDelegate)
	serverMock := new(reportingmock.ServerDelegate)

	sampleSnapshot := csnap.Snapshot{
		ID:        "snapshot-1",
		Timestamp: time.Now().UTC(),
		Version:   2,
	}
	data, err := json.Marshal(sampleSnapshot)
	require.NoError(t, err)

	stateMock.On("CensusListAll").Return(uint64(42), []*state.CensusSnapshot{
		{
			ID:     sampleSnapshot.ID,
			TS:     sampleSnapshot.Timestamp,
			TSUnix: sampleSnapshot.Timestamp.Unix(),
			Data:   data,
		},
	}, nil)

	rm := &ReportingManager{
		logger:            logger,
		server:            serverMock,
		stateProvider:     stateMock,
		snapshotRetention: DefaultSnapshotRetention,
	}
	rm.LicenseManager = mockLicenseManager(t)

	index, snapshots, err := rm.ListAllSnapshots()
	require.NoError(t, err)
	require.Equal(t, uint64(42), index)
	require.Len(t, snapshots, 1)
	require.Equal(t, sampleSnapshot.ID, snapshots[0].ID)

	stateMock.AssertExpectations(t)
}

func TestReportingManager_ResolveCustomerID(t *testing.T) {
	rm := &ReportingManager{logger: hclog.NewNullLogger()}
	rm.LicenseManager = mockLicenseManager(t)

	customerID, err := rm.ResolveCustomerID()
	require.NoError(t, err)
	require.NotEmpty(t, customerID)

	rm.LicenseManager = nil
	cached, err := rm.ResolveCustomerID()
	require.NoError(t, err)
	require.Equal(t, customerID, cached)

	rm.customerID = ""
	_, err = rm.ResolveCustomerID()
	require.Error(t, err)
}

type roundTripper func(*http.Request) (*http.Response, error)

func (rt roundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return rt(r)
}

func TestReportingManager_SendManualBundle(t *testing.T) {
	rm := &ReportingManager{logger: hclog.NewNullLogger()}

	var receivedBody []byte
	client := retryablehttp.NewClient()
	client.HTTPClient = &http.Client{
		Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			receivedBody = body
			require.Equal(t, "application/json", r.Header.Get("Content-Type"))
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("ok")),
			}
			return resp, nil
		}),
	}
	rm.manualHTTPClient = client
	rm.manualServiceAddress = "http://example.com"

	payload := []byte(`{"version":"2"}`)
	require.NoError(t, rm.SendManualBundle(payload))
	require.Equal(t, payload, receivedBody)

	err := rm.SendManualBundle(nil)
	require.Error(t, err)
}
