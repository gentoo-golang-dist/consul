//go:build consulent

package reporting

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/consul/reporting/reportingmock"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-licensing/v3"
	memdb "github.com/hashicorp/go-memdb"
	mock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	TestProcessID = "01GY641JC86Z5AS62CRRYXE8NB"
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
	rm := NewReportingManager(hclog.NewNullLogger(), EntDeps{}, reportingmock.NewServerDelegate(t), reportingmock.NewStateDelegate(t))

	require.Nil(t, rm)
}

func Test_StartReportingAgent_NonLeader(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.EXPECT().IsLeader().Return(false).Once()
	mockState := reportingmock.NewStateDelegate(t)

	rm := NewReportingManager(hclog.NewNullLogger(), EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState)

	err := rm.StartReportingAgent()
	require.NoError(t, err)
	require.Nil(t, rm.CAgent)
}

func Test_StartReportingAgent_Leader(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.EXPECT().IsLeader().Return(true).Twice()
	mockServer.EXPECT().GetSystemMetadata(SystemMetadataReportingProcessID).Return(TestProcessID, nil).Once()
	mockState := reportingmock.NewStateDelegate(t)

	rm := NewReportingManager(hclog.NewNullLogger(), EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState)
	mockState.EXPECT().NodeUsage().Return(uint64(1), state.NodeUsage{Nodes: 5}, nil).Once()
	mockState.EXPECT().ServiceUsage(mock.Anything, false).Return(uint64(1), structs.ServiceUsage{BillableServiceInstances: 10}, nil).Once()

	err := rm.StartReportingAgent()
	require.NoError(t, err)
	require.NotNil(t, rm.CAgent)
	rm.StopReportingAgent()
}

func Test_StartReportingAgent_GetSystemMetadata_Failed(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.EXPECT().IsLeader().Return(true).Once()
	mockServer.EXPECT().GetSystemMetadata(SystemMetadataReportingProcessID).Return(TestProcessID, errors.New("failed to fetch process id")).Once()
	mockState := reportingmock.NewStateDelegate(t)

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, EntDeps{LicenseManager: mockLM}, mockServer, mockState)

	err := rm.StartReportingAgent()
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to fetch process id")
	require.Nil(t, rm.CAgent)
}

func Test_StartReportingAgent_SetSystemMetadataKey_Failed(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.EXPECT().IsLeader().Return(true).Once()
	mockServer.EXPECT().GetSystemMetadata(SystemMetadataReportingProcessID).Return("", nil).Once()
	mockServer.EXPECT().SetSystemMetadataKey(SystemMetadataReportingProcessID, mock.Anything).
		Return(errors.New("failed to set process id")).
		Once()
	mockState := reportingmock.NewStateDelegate(t)

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, EntDeps{LicenseManager: mockLM}, mockServer, mockState)

	err := rm.StartReportingAgent()
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to set process id")
	require.Nil(t, rm.CAgent)
}

func Test_StartReportingAgent_New_ProcessID(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.EXPECT().IsLeader().Return(true).Twice()
	mockServer.EXPECT().GetSystemMetadata(SystemMetadataReportingProcessID).Return("", nil).Once()
	mockServer.EXPECT().SetSystemMetadataKey(SystemMetadataReportingProcessID, mock.AnythingOfType("string")).
		Return(nil).
		Once()
	mockState := reportingmock.NewStateDelegate(t)

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, EntDeps{LicenseManager: mockLM}, mockServer, mockState)
	mockState.EXPECT().NodeUsage().Return(uint64(1), state.NodeUsage{Nodes: 5}, nil).Once()
	mockState.EXPECT().ServiceUsage(mock.Anything, false).Return(uint64(1), structs.ServiceUsage{BillableServiceInstances: 10}, nil).Once()

	err := rm.StartReportingAgent()
	require.NoError(t, err)

	require.NotNil(t, rm.CAgent)
	require.NotEmpty(t, rm.CAgent.ProcessID)
}

func Test_StartReportingAgent_Use_Existing_ProcessID(t *testing.T) {
	mockServer := reportingmock.NewServerDelegate(t)
	mockServer.EXPECT().IsLeader().Return(true).Twice()
	mockServer.EXPECT().GetSystemMetadata(SystemMetadataReportingProcessID).Return(TestProcessID, nil).Once()

	mockState := reportingmock.NewStateDelegate(t)

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, EntDeps{LicenseManager: mockLM}, mockServer, mockState)
	mockState.EXPECT().NodeUsage().Return(uint64(1), state.NodeUsage{Nodes: 5}, nil).Once()
	mockState.EXPECT().ServiceUsage(mock.Anything, false).Return(uint64(1), structs.ServiceUsage{BillableServiceInstances: 10}, nil).Once()
	err := rm.StartReportingAgent()
	require.NoError(t, err)

	require.NotNil(t, rm.CAgent)
	require.NotEmpty(t, rm.CAgent.ProcessID)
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
			mockServer.EXPECT().IsLeader().Return(true).Times(3)
			mockServer.EXPECT().GetSystemMetadata(SystemMetadataReportingProcessID).Return(TestProcessID, nil).Once()

			mockState := reportingmock.NewStateDelegate(t)

			mockState.EXPECT().NodeUsage().
				Return(uint64(1), state.NodeUsage{
					Nodes: tc.numberOfNodes,
				}, nil).
				Twice()
			mockState.EXPECT().ServiceUsage(memdb.WatchSet(nil), false).
				Return(uint64(1), structs.ServiceUsage{
					BillableServiceInstances: tc.numberOfServices,
				}, nil).
				Twice()

			rm := NewReportingManager(hclog.NewNullLogger(), EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState)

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
			mockServer.EXPECT().IsLeader().Return(true).Times(3)
			mockServer.EXPECT().GetSystemMetadata(SystemMetadataReportingProcessID).
				Return(TestProcessID, nil).Once()

			mockState := reportingmock.NewStateDelegate(t)
			if tc.nodeUsageError != nil {
				mockState.EXPECT().NodeUsage().
					Return(uint64(1), state.NodeUsage{
						Nodes: 0,
					}, tc.nodeUsageError).
					Twice()
			} else {
				mockState.EXPECT().NodeUsage().
					Return(uint64(1), state.NodeUsage{
						Nodes: 1,
					}, nil).
					Twice()
			}
			if tc.serviceInstancesError != nil {
				mockState.EXPECT().ServiceUsage(mock.Anything, false).
					Return(uint64(1), structs.ServiceUsage{
						BillableServiceInstances: 0,
					}, tc.serviceInstancesError).
					Twice()
			}

			rm := NewReportingManager(hclog.NewNullLogger(), EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer, mockState)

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
