// +build consulent

package license

import (
	"crypto/rand"
	"encoding/base64"
	"log"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/go-licensing"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ed25519"
)

var (
	testingPublicKey  ed25519.PublicKey
	testingPrivateKey ed25519.PrivateKey
	testingLogger     *log.Logger
)

func init() {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return
	}
	testingPublicKey = publicKey
	testingPrivateKey = privateKey
	builtinPublicKeys = append(builtinPublicKeys, base64.StdEncoding.EncodeToString(testingPublicKey))

	f, err := os.OpenFile(os.DevNull, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err == nil {
		testingLogger = log.New(f, "", log.LstdFlags)
	}
}

func genLicenseAll(t *testing.T, licenseId, customerId, installId, product, pkg string, issue, validFrom, validTo time.Time, temp bool) string {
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

	signed, err := lic.SignedString(testingPrivateKey)
	require.NoError(t, err)
	return signed
}

func genLicenseConsulTest(t *testing.T, installId, pkg string, issue, validFrom, validTo time.Time) string {
	return genLicenseAll(t, "testing", "testing", installId, "consul", pkg, issue, validFrom, validTo, false)
}

func newManager(t *testing.T, cfg *LicensingConfig) *LicenseManager {
	mgr, err := NewLicenseManager(testingLogger, cfg)
	require.NoError(t, err)
	return mgr
}

func TestManager_Temporary(t *testing.T) {
	if PerpetualTempLicense {
		t.Skip("test is irrelevant for premium or pro")
	}

	mgr := newManager(t, &LicensingConfig{ExpirationCheckInterval: time.Minute, IsServer: false})
	require.WithinDuration(t, time.Now().Add(time.Minute*30), mgr.license.ExpirationTime, time.Second*5)
	// make sure our default license includes premium features
	require.True(t, mgr.HasFeature(FeatureAdvancedFederation))

	// ensure servers are given 6 hour temp licenses
	mgr = newManager(t, &LicensingConfig{ExpirationCheckInterval: time.Minute, IsServer: true})
	require.WithinDuration(t, time.Now().Add(time.Hour*6), mgr.license.ExpirationTime, time.Second*5)
}

func TestManager_TemporaryAltPackage(t *testing.T) {
	if PerpetualTempLicense {
		t.Skip("test is irrelevant for premium or pro")
	}
	mgr := newManager(t, &LicensingConfig{ExpirationCheckInterval: time.Minute, TemporaryLicensePackage: "pro"})
	require.WithinDuration(t, time.Now().Add(time.Minute*30), mgr.license.ExpirationTime, time.Second*5)
	// make sure our default license includes premium features
	require.False(t, mgr.HasFeature(FeatureAdvancedFederation))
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
