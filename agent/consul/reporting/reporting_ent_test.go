//go:build consulent
// +build consulent

package reporting

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-licensing/v3"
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
	rm := NewReportingManager(hclog.NewNullLogger(), EntDeps{}, &MockServerDelegate{})

	require.Nil(t, rm)
}

func Test_StartReportingAgent_NonLeader(t *testing.T) {
	mockServer := &MockServerDelegate{}
	mockServer.On("IsLeader").
		Return(false).
		Once()
	rm := NewReportingManager(hclog.NewNullLogger(), EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer)

	err := rm.StartReportingAgent()
	require.NoError(t, err)
	require.Nil(t, rm.CAgent)
	mockServer.AssertExpectations(t)
}

func Test_StartReportingAgent_Leader(t *testing.T) {
	mockServer := &MockServerDelegate{}
	mockServer.On("IsLeader").
		Return(true).
		Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).
		Return(TestProcessID, nil).
		Once()
	rm := NewReportingManager(hclog.NewNullLogger(), EntDeps{LicenseManager: mockLicenseManager(t)}, mockServer)

	err := rm.StartReportingAgent()
	require.NoError(t, err)
	require.NotNil(t, rm.CAgent)
	mockServer.AssertExpectations(t)
}

func Test_StartReportingAgent_GetSystemMetadata_Failed(t *testing.T) {
	mockServer := &MockServerDelegate{}
	mockServer.On("IsLeader").
		Return(true).
		Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).
		Return(TestProcessID, errors.New("failed to fetch process id")).
		Once()

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, EntDeps{LicenseManager: mockLM}, mockServer)

	err := rm.StartReportingAgent()
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to fetch process id")
	require.Nil(t, rm.CAgent)
	mockServer.AssertExpectations(t)
}

func Test_StartReportingAgent_SetSystemMetadataKey_Failed(t *testing.T) {
	mockServer := &MockServerDelegate{}
	mockServer.On("IsLeader").
		Return(true).
		Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).
		Return("", nil).
		Once()
	mockServer.On("SetSystemMetadataKey", SystemMetadataReportingProcessID, mock.Anything).
		Return(errors.New("failed to set process id")).
		Once()

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, EntDeps{LicenseManager: mockLM}, mockServer)

	err := rm.StartReportingAgent()
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to set process id")
	require.Nil(t, rm.CAgent)
	mockServer.AssertExpectations(t)
}

func Test_StartReportingAgent_New_ProcessID(t *testing.T) {
	mockServer := &MockServerDelegate{}
	mockServer.On("IsLeader").
		Return(true).
		Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).
		Return("", nil).
		Once()
	mockServer.On("SetSystemMetadataKey", SystemMetadataReportingProcessID, mock.AnythingOfType("string")).
		Return(nil).
		Once()

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, EntDeps{LicenseManager: mockLM}, mockServer)

	err := rm.StartReportingAgent()
	require.NoError(t, err)

	require.NotNil(t, rm.CAgent)
	require.NotEmpty(t, rm.CAgent.ProcessID)

	mockServer.AssertNumberOfCalls(t, "SetSystemMetadataKey", 1)
	mockServer.AssertCalled(t, "SetSystemMetadataKey", SystemMetadataReportingProcessID, string(rm.CAgent.ProcessID))
	mockServer.AssertExpectations(t)
}

func Test_StartReportingAgent_Use_Existing_ProcessID(t *testing.T) {
	mockServer := &MockServerDelegate{}
	mockServer.On("IsLeader").
		Return(true).
		Once()
	mockServer.On("GetSystemMetadata", SystemMetadataReportingProcessID).
		Return(TestProcessID, nil).
		Once()

	logger := hclog.NewNullLogger()
	mockLM := mockLicenseManager(t)

	rm := NewReportingManager(logger, EntDeps{LicenseManager: mockLM}, mockServer)

	err := rm.StartReportingAgent()
	require.NoError(t, err)

	require.NotNil(t, rm.CAgent)
	require.NotEmpty(t, rm.CAgent.ProcessID)

	mockServer.AssertNumberOfCalls(t, "SetSystemMetadataKey", 0)
	mockServer.AssertExpectations(t)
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
