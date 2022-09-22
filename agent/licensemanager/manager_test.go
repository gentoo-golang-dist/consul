//go:build consulent
// +build consulent

package licensemanager

import (
	"crypto/rand"
	"encoding/base64"
	"io/ioutil"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-licensing/v3"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ed25519"
)

var (
	testingPublicKey  ed25519.PublicKey
	testingPrivateKey ed25519.PrivateKey

	allModules map[string]interface{} = map[string]interface{}{
		"modules": []string{
			"global-visibility-routing-scale",
			"governance-policy",
		},
	}
)

func init() {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return
	}
	testingPublicKey = publicKey
	testingPrivateKey = privateKey
	builtinPublicKeys = append(builtinPublicKeys, base64.StdEncoding.EncodeToString(testingPublicKey))
}

func signLicense(t *testing.T, lic *licensing.License) string {
	t.Helper()
	signed, err := lic.SignedString(testingPrivateKey)
	require.NoError(t, err)
	return signed
}

func genLicenseConsulTest(t *testing.T, installId, pkg string, issue, validFrom, validTo time.Time) string {
	t.Helper()
	lic := &licensing.License{
		LicenseID:      "testing",
		CustomerID:     "testing",
		IssueTime:      issue,
		StartTime:      validFrom,
		ExpirationTime: validTo,
		Product:        ProductName,
		InstallationID: installId,
		Flags: map[string]interface{}{
			"package": pkg,
		},
	}

	return signLicense(t, lic)
}

func genLicense(t *testing.T, duration time.Duration, evaluation bool, flags map[string]interface{}) string {
	t.Helper()
	now := time.Now()

	expiration := now.Add(duration)
	lic := &licensing.License{
		LicenseID:         "testing",
		CustomerID:        "testing",
		IssueTime:         now,
		StartTime:         now,
		ExpirationTime:    expiration,
		TerminationTime:   expiration.Add(time.Hour * 24),
		IgnoreTermination: !evaluation,
		Product:           ProductName,
		InstallationID:    "*",
		Flags:             flags,
	}

	return signLicense(t, lic)
}

func newManager(t *testing.T, initialLicense string, cfg *LicensingConfig) *LicenseManager {
	logger := hclog.New(&hclog.LoggerOptions{Output: ioutil.Discard})
	mgr, err := New(logger, cfg)
	require.NoError(t, err)
	_, err = mgr.Configure(initialLicense, nil, nil)
	require.NoError(t, err)
	return mgr
}

func TestManager_Configure(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		lic := genLicense(t, time.Minute, false, allModules)
		logger := hclog.NewNullLogger()
		mgr, err := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
		})

		require.NoError(t, err)

		parsed, err := mgr.Configure(lic, nil, nil)
		require.NoError(t, err)
		require.NotNil(t, parsed)
	})

	t.Run("ok, evaluation license", func(t *testing.T) {
		lic := genLicense(t, time.Minute, true, allModules)
		logger := hclog.NewNullLogger()
		mgr, err := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
		})

		require.NoError(t, err)

		parsed, err := mgr.Configure(lic, nil, nil)
		require.NoError(t, err)
		require.NotNil(t, parsed)
	})

	t.Run("expired, but build date before expiration", func(t *testing.T) {
		lic := genLicense(t, -time.Nanosecond, false, allModules)
		logger := hclog.NewNullLogger()
		mgr, err := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
			BuildDate:               time.Now().Add(-time.Minute * 60),
		})

		require.NoError(t, err)

		parsed, err := mgr.Configure(lic, nil, nil)
		require.NoError(t, err)
		require.NotNil(t, parsed)
	})

	t.Run("expired, no build date", func(t *testing.T) {
		lic := genLicense(t, -time.Nanosecond, false, allModules)
		logger := hclog.NewNullLogger()
		mgr, err := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
		})

		require.NoError(t, err)

		parsed, err := mgr.Configure(lic, nil, nil)
		require.NoError(t, err)
		require.NotNil(t, parsed)
	})

	t.Run("expired, and build date post expiration", func(t *testing.T) {
		lic := genLicense(t, -time.Nanosecond, false, allModules)
		logger := hclog.NewNullLogger()
		mgr, err := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
			BuildDate:               time.Now().Add(time.Minute * 60),
		})

		require.NoError(t, err)

		parsed, err := mgr.Configure(lic, nil, nil)
		require.Error(t, err)
		require.Nil(t, parsed)
	})

	t.Run("evaluation license, grace period", func(t *testing.T) {
		lic := genLicense(t, -time.Nanosecond, true, allModules)
		logger := hclog.NewNullLogger()
		mgr, err := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
			BuildDate:               time.Now().Add(-time.Minute * 60),
		})

		require.NoError(t, err)

		parsed, err := mgr.Configure(lic, nil, nil)
		require.NoError(t, err)
		require.NotNil(t, parsed)
	})

	t.Run("evaluation license, post-termination", func(t *testing.T) {
		lic := genLicense(t, -time.Hour*100, true, allModules)
		logger := hclog.NewNullLogger()
		mgr, err := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
			BuildDate:               time.Now().Add(-time.Hour * 101),
		})

		require.NoError(t, err)

		parsed, err := mgr.Configure(lic, nil, nil)
		require.Error(t, err)
		require.Nil(t, parsed)
	})
}

func TestManager_Temporary(t *testing.T) {
	if BuiltinLicense {
		t.Skip("test is irrelevant for premium or pro")
	}

	logger := hclog.New(&hclog.LoggerOptions{Output: ioutil.Discard})
	mgr, err := New(logger, &LicensingConfig{ExpirationCheckInterval: time.Minute})
	require.NoError(t, err)
	_, err = mgr.Configure("", nil, nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "a Consul Enterprise license must be specified when configuring the license manager")
}

func TestManager_SetLicense(t *testing.T) {
	original := genLicenseConsulTest(t, "*", "pro", time.Now(), time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	mgr := newManager(t, original, &LicensingConfig{ExpirationCheckInterval: time.Minute})
	signed := genLicenseConsulTest(t, "*", "premium", time.Now(), time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	lic, err := mgr.SetLicense(signed)
	require.NoError(t, err)
	require.NotNil(t, lic)
}

func TestManager_BadLicense(t *testing.T) {
	original := genLicenseConsulTest(t, "*", "pro", time.Now(), time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	mgr := newManager(t, original, &LicensingConfig{ExpirationCheckInterval: time.Minute})
	signed := genLicenseConsulTest(t, "*", "pro", time.Now(), time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	signed += "invalid"
	lic, err := mgr.SetLicense(signed)
	require.Error(t, err)
	require.Nil(t, lic)
}

func TestManager_LicenseReset(t *testing.T) {
	original := genLicenseConsulTest(t, "*", "pro", time.Now(), time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	mgr := newManager(t, original, &LicensingConfig{ExpirationCheckInterval: time.Minute})

	if BuiltinLicense {
		lic, err := mgr.ResetLicense()
		require.NoError(t, err)
		require.NotNil(t, lic)
		signed, builtin := mgr.SignedLicense()
		require.True(t, builtin)
		require.NotEmpty(t, signed)
		require.Equal(t, builtinLicenseSigned, signed)
	} else {
		_, err := mgr.ResetLicense()
		require.Error(t, err)
		require.Contains(t, err.Error(), "builtin licenses are unsupported")
	}
}
