//go:build consulent && (consulpro || consulprem)
// +build consulent
// +build consulpro consulprem

// These build tags look odd but what they mean is that this requires consul enterprise
// and that either the consulpro or consulprem build tags must also be included.
// So Go will AND multiple lines of build tags and OR multiple tags on a single line.
// The end result is that non pro/premium binaries will not even have this code to
// generate builtin licenses

package licensemanager

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/hashicorp/go-licensing/v2"
)

const (
	builtinLicenseStartOffset = -5 * time.Minute
	builtinLicenseDuration    = 30 * 365 * 24 * time.Hour
	builtinLicenseID          = "permanent"

	BuiltinLicense = true
)

// init is going to generate a builtin license and store it in a global var
// additionally the pub key it uses to sign the license will be appended
// to the builtinPublicKeys var so that all license manager instantiations
// pick it up.
func init() {
	pub, signed, err := builtinLicense(builtinLicensePackage)
	if err != nil {
		panic(fmt.Errorf("error generating builtin license: %w", err))
	}

	builtinLicenseSigned = signed
	// add to the list of public keys to accept
	builtinPublicKeys = append(builtinPublicKeys, base64.StdEncoding.EncodeToString(pub))
}

func builtinLicense(pkg string) (ed25519.PublicKey, string, error) {
	now := time.Now()
	lic := &licensing.License{
		LicenseID:      builtinLicenseID,
		CustomerID:     builtinLicenseID,
		IssueTime:      now,
		StartTime:      now.Add(builtinLicenseStartOffset),
		ExpirationTime: now.Add(builtinLicenseDuration),
		Product:        ProductName,
		InstallationID: "*",
		// TODO (mkeeler) this should probably generate this with some func in the consul-licensing module
		Flags: map[string]interface{}{
			"package": pkg,
		},
	}

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}

	signed, err := lic.SignedString(privateKey)
	if err != nil {
		return nil, "", err
	}

	return publicKey, signed, nil
}
