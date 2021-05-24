// +build consulent

package licensemanager

import (
	"crypto/rand"
	"encoding/base64"
	"io/ioutil"
	"testing"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-licensing"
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

func genLicenseAll(t *testing.T, licenseId, customerId, installId, product, pkg string, issue, validFrom, validTo time.Time, temp bool) string {
	t.Helper()
	lic := &licensing.License{
		LicenseID:      licenseId,
		CustomerID:     customerId,
		IssueTime:      issue,
		StartTime:      validFrom,
		ExpirationTime: validTo,
		Product:        product,
		InstallationID: installId,
		Flags: map[string]interface{}{
			"package":   pkg,
			"temporary": temp,
		},
	}

	return signLicense(t, lic)
}

func genLicenseConsulTest(t *testing.T, installId, pkg string, issue, validFrom, validTo time.Time) string {
	t.Helper()
	return genLicenseAll(t, "testing", "testing", installId, "consul", pkg, issue, validFrom, validTo, false)
}

func genLicense(t *testing.T, duration time.Duration, flags map[string]interface{}) string {
	t.Helper()
	now := time.Now()

	lic := &licensing.License{
		LicenseID:      "testing",
		CustomerID:     "testing",
		IssueTime:      now,
		StartTime:      now,
		ExpirationTime: now.Add(duration),
		Product:        productName,
		InstallationID: "*",
		Flags:          flags,
	}

	return signLicense(t, lic)
}

func newManager(t *testing.T, cfg *LicensingConfig) *LicenseManager {
	logger := hclog.New(&hclog.LoggerOptions{Output: ioutil.Discard})
	mgr := New(logger, cfg)
	_, err := mgr.Configure("", nil, nil)
	require.NoError(t, err)
	return mgr
}

func TestManager_Configure(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		lic := genLicense(t, time.Minute, allModules)
		logger := hclog.NewNullLogger()
		mgr := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
		})

		parsed, err := mgr.Configure(lic, nil, nil)
		require.NoError(t, err)
		require.NotNil(t, parsed)
	})

	t.Run("expired", func(t *testing.T) {
		lic := genLicense(t, time.Nanosecond, allModules)
		logger := hclog.NewNullLogger()
		mgr := New(logger, &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
		})

		parsed, err := mgr.Configure(lic, nil, nil)
		require.Error(t, err)
		require.Nil(t, parsed)
	})

}

func TestManager_Temporary(t *testing.T) {
	if PerpetualTempLicense {
		t.Skip("test is irrelevant for premium or pro")
	}

	mgr := newManager(t, &LicensingConfig{ExpirationCheckInterval: time.Minute})
	require.WithinDuration(t, time.Now().Add(time.Hour*6), mgr.license.ExpirationTime, time.Second*5)
	// make sure our default license includes premium features
	require.True(t, mgr.HasFeature(license.FeatureAdvancedFederation))

	// ensure servers are given 6 hour temp licenses
	mgr = newManager(t, &LicensingConfig{ExpirationCheckInterval: time.Minute})
	require.WithinDuration(t, time.Now().Add(time.Hour*6), mgr.license.ExpirationTime, time.Second*5)
}

func TestManager_TemporaryAltPackage(t *testing.T) {
	if PerpetualTempLicense {
		t.Skip("test is irrelevant for premium or pro")
	}
	mgr := newManager(t, &LicensingConfig{ExpirationCheckInterval: time.Minute, TemporaryLicensePackage: "pro"})
	require.WithinDuration(t, time.Now().Add(time.Hour*6), mgr.license.ExpirationTime, time.Second*5)
	// make sure our default license includes premium features
	require.False(t, mgr.HasFeature(license.FeatureAdvancedFederation))
}

func TestManager_SetLicense(t *testing.T) {
	mgr := newManager(t, &LicensingConfig{ExpirationCheckInterval: time.Minute})
	signed := genLicenseConsulTest(t, "*", "pro", time.Now(), time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	lic, err := mgr.SetLicense(signed)
	require.NoError(t, err)
	require.NotNil(t, lic)
}

func TestManager_BadLicense(t *testing.T) {
	mgr := newManager(t, &LicensingConfig{ExpirationCheckInterval: time.Minute})
	signed := genLicenseConsulTest(t, "*", "pro", time.Now(), time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
	signed += "invalid"
	lic, err := mgr.SetLicense(signed)
	require.Error(t, err)
	require.Nil(t, lic)
}
