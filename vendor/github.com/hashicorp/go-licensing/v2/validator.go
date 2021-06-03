package licensing

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	multierror "github.com/hashicorp/go-multierror"
)

var (
	// ErrLicenseEmpty is returned when trying to set an empty license
	ErrLicenseEmpty = errors.New("empty license")

	// ErrMissingProduct is returned with a license has no product name
	ErrMissingProduct = errors.New("license is missing a product name")

	// ErrMissingInstallationID is returned when a license has no installation ID
	ErrMissingInstallationID = errors.New("license is missing an installation ID")

	// ErrProductNameMismatch is returned when the Watcher product name does
	// not match the license's product name
	ErrProductNameMismatch = errors.New("product name mismatch")

	// ErrInstallationIDMistmatch indicates that the installation id
	// provided to the validator doesn't match the installation id
	// embedded within the license.
	ErrInstallationIDMismatch = errors.New("installation id mismatch")

	// ErrNoPubKeys is returned when we attempt validation without public
	// keys to validate the signatures.
	ErrNoPubKeys = errors.New("no public keys")

	// ErrUnsupportedKeyType indicates that the type of pulic key
	// was not of a supported type. Currently only ED25519 keys
	// are supported
	ErrUnsupportedKeyType = errors.New("unsupported key type")

	// ErrNoStart indicates that the license is missing a start time
	ErrNoStart = errors.New("license is missing a start time")

	// ErrNotYetValid indicates that the license start time is in the future
	ErrNotYetValid = errors.New("license is not yet valid")

	// ErrNoExpiration indicates that the license is missing an expiration time
	ErrNoExpiration = errors.New("license is missing an expiration time")

	// ErrTerminationBeforeExpiration indicates that the licenses termination
	// time is to to occur before its expiration time.
	ErrTerminationBeforeExpiration = errors.New("license termination time is before expiration time")

	// ErrNoLongerValid indicates that the license has already expired
	ErrNoLongerValid = errors.New("license is no longer valid")

	// ErrNoIssueTime indicates that the license is missing its issue time
	ErrNoIssueTime = errors.New("license is missing an issue time")

	// ErrFutureIssueTime indicates that the issue time is in the future.
	ErrFutureIssueTime = errors.New("issue time is in the future")

	// ErrInvalidIntermediatePublicKey indicates that the intermeidate signing authority
	// in the license is invalid
	ErrInvalidIntermediatePublicKey = errors.New("invalid intermediate public key")

	// ErrInvalidLicenseViaIntermediateSig indicates that the license signature cannot
	// be verified by the intermediate signing authority embedded in the license.
	ErrInvalidLicenseViaIntermediateSig = errors.New("license bytes not verified by intermediate signature")

	// ErrMissingCustomerID indicates that the customer id field of the license is empty
	ErrMissingCustomerID = errors.New("license is missing a customer ID")

	// ErrMissingLicenseID indicates that the license id field of the license is empty
	ErrMissingLicenseID = errors.New("license is missing a license ID")
)

// Validator is the type used to validate a license
type Validator struct {
	// l protects access to some of the internal fields such as the productName and installationID
	l sync.Mutex

	// The public keys valid for signature verification
	pubKeys []ed25519.PublicKey

	productName    string
	installationID string

	validationFunc func(*License) error
}

// ValidationFunc is the signature to be used for callback functions that
// the Validator type will use to perform product specific validations.
type ValidationFunc func(*License) error

func parseKeys(keys []string) ([]ed25519.PublicKey, error) {
	var parsed []ed25519.PublicKey
	for _, pubKey := range keys {
		keyBytes, err := base64.StdEncoding.DecodeString(pubKey)
		if err != nil {
			return nil, fmt.Errorf("error decoding public key: %w", err)
		}

		if len(keyBytes) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("public key is the wrong size")
		}

		parsed = append(parsed, ed25519.PublicKey(keyBytes))
	}

	return parsed, nil
}

func joinKeys(a, b []ed25519.PublicKey) []ed25519.PublicKey {
	keys := make([]ed25519.PublicKey, 0)
	keys = append(keys, a...)
	keys = append(keys, b...)
	return keys
}

// NewValidatorWithParsedKeys will create a Validator that is configured with the given parameters.
func NewValidatorWithParsedKeys(pubKeys []ed25519.PublicKey, productName string, installationID string, extraValidation ValidationFunc) (*Validator, error) {
	return &Validator{
		pubKeys:        joinKeys(parsedBuiltInPubKeys, pubKeys),
		productName:    productName,
		installationID: installationID,
		validationFunc: extraValidation,
	}, nil
}

// NewValidator will create a Validator that is configured with the given parameters.
func NewValidator(pubKeys []string, productName string, installationID string, extraValidation ValidationFunc) (*Validator, error) {
	parsed, err := parseKeys(pubKeys)
	if err != nil {
		return nil, err
	}

	return NewValidatorWithParsedKeys(parsed, productName, installationID, extraValidation)
}

// SetInstallationID sets the installation ID for the watcher. There are some
// cases where the installation ID is not known when initializing the watcher
// and we need to set it after initializing.
func (v *Validator) SetInstallationID(id string) {
	v.l.Lock()
	defer v.l.Unlock()
	v.installationID = id
}

// Validate will parse the license and run all validations against it.
// If the signature is okay and the license is structurally sound then
// the parsed license is still returned even if there are errors. This
// is meant to allow consumers to potentially show the license in addition
// to the errors about it.
func (v *Validator) Validate(license string) (*License, error) {
	licenseBytes, err := v.validateSignature(license)
	if err != nil {
		return nil, err
	}

	return v.validateLicense(licenseBytes)
}

// validateBytes is used to validate arbitrary bytes slices against
// known public keys with the provided signature.
func (v *Validator) validateBytes(blob, sigBytes []byte) error {
	for _, pubKey := range v.pubKeys {
		if ed25519.Verify(pubKey, blob, sigBytes) {
			return nil
		}
	}

	return fmt.Errorf("signature invalid for license; tried %d key(s)", len(v.pubKeys))
}

// Internal method to parse and validate a license. If the license is valid,
// the validated bytes comprising the information JSON is returned and the
// error is nil, otherwise the error describes the problem.
func (v *Validator) validateSignature(license string) ([]byte, error) {
	if len(license) == 0 {
		return nil, ErrLicenseEmpty
	}

	if len(v.pubKeys) == 0 {
		return nil, fmt.Errorf("no public keys")
	}

	ver, license, err := ParseVersion(license)
	if err != nil {
		return nil, err
	}

	// Validate that we have a known version and react accordingly
	switch ver {
	case 1:
		licenseBytes, sigStr, err := V1Parse(license)
		if err != nil {
			return nil, err
		}
		sig, err := v1SigParse(sigStr)
		if err != nil {
			return nil, err
		}
		if err = v.validateBytes(licenseBytes, sig); err != nil {
			return nil, err
		}
		return licenseBytes, nil
	case 2:
		licenseBytes, sigStr, err := V1Parse(license)
		if err != nil {
			return nil, err
		}
		intSig, ia, err := v2SigParse(sigStr)
		if err != nil {
			return nil, err
		}
		if err = v.validateV2License(ia, licenseBytes, intSig); err != nil {
			return nil, err
		}
		return licenseBytes, nil
	default:
		return nil, fmt.Errorf("unknown version: %d", ver)
	}
}

// validateV2License first checks the validity of the intermediate public
// key with a stored public key and then checks the license payload with the
// intermediate public key
func (v *Validator) validateV2License(ia *IntermediateAuthority, licenseBytes, intSig []byte) error {
	// First validate the intermediate public key
	if err := v.validateBytes([]byte(ia.PublicKey), ia.RootSignature); err != nil {
		return ErrInvalidIntermediatePublicKey
	}
	// Then use the intermediate public key to validate the license payload
	if !ed25519.Verify(ia.PublicKey, licenseBytes, intSig) {
		return ErrInvalidLicenseViaIntermediateSig
	}
	return nil
}

// Internal method to parse license bytes and perform any needed validations
func (v *Validator) validateLicense(licenseBytes []byte) (*License, error) {
	lic := new(License)
	if err := json.Unmarshal(licenseBytes, lic); err != nil {
		return nil, fmt.Errorf("error parsing JSON license: %w", err)
	}

	// If not set, default the value of termination time to expiration time. This behavior
	// is required for backwards compatibility of licenses issued before termination time
	// was included in the license
	if lic.TerminationTime.IsZero() {
		lic.TerminationTime = lic.ExpirationTime
	}

	// need to hold the lock while accessing some internals such as the installationID
	// which might change after creation.
	v.l.Lock()
	defer v.l.Unlock()

	now := time.Now()

	var err error
	if lic.StartTime.IsZero() {
		err = multierror.Append(err, ErrNoStart)
	}
	if lic.StartTime.After(now) {
		err = multierror.Append(err, ErrNotYetValid)
	}
	if lic.ExpirationTime.IsZero() {
		err = multierror.Append(err, ErrNoExpiration)
	}
	if lic.TerminationTime.Before(lic.ExpirationTime) {
		err = multierror.Append(err, ErrTerminationBeforeExpiration)
	}
	if lic.TerminationTime.Before(now) {
		err = multierror.Append(err, ErrNoLongerValid)
	}
	if lic.IssueTime.IsZero() {
		err = multierror.Append(err, ErrNoIssueTime)
	}
	if lic.IssueTime.After(now) {
		err = multierror.Append(err, ErrFutureIssueTime)
	}
	if lic.Product == "" {
		err = multierror.Append(err, ErrMissingProduct)
	}
	if lic.CustomerID == "" {
		err = multierror.Append(err, ErrMissingCustomerID)
	}
	if lic.LicenseID == "" {
		err = multierror.Append(err, ErrMissingLicenseID)
	}
	if lic.InstallationID == "" {
		err = multierror.Append(err, ErrMissingInstallationID)
	}

	// verify the product name of the license matches the required product name
	// if one was given
	if v.productName != "" && lic.Product != "*" && lic.Product != v.productName {
		err = multierror.Append(err, ErrProductNameMismatch)
	}

	// Verify that the installation ID provided in the license matches the
	// installation ID.  If the InstallationID in the license equals *,
	// ignore the installation ID.
	if v.installationID != "" && lic.InstallationID != "*" && lic.InstallationID != v.installationID {
		err = multierror.Append(err, ErrInstallationIDMismatch)
	}

	if v.validationFunc != nil {
		if cbErr := v.validationFunc(lic); cbErr != nil {
			err = multierror.Append(err, cbErr)
		}
	}

	return lic, err
}
