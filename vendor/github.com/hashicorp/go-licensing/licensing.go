package licensing

import (
	"crypto"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/errwrap"
	multierror "github.com/hashicorp/go-multierror"
	"github.com/mitchellh/copystructure"
	"golang.org/x/crypto/ed25519"
)

var (
	// The default expiration check interval
	defaultExpirationCheckInterval = 30 * time.Second

	builtInPubKeys = []string{}
)

// License represents a license. A few useful items are pulled out to the top
// level; the rest is kept as product-specific flags.
type License struct {
	// The unique identifier of the license
	LicenseID string `json:"license_id" jsonapi:"primary,license"`

	// The customer ID associated with the license
	CustomerID string `json:"customer_id" jsonapi:"attr,customer_id"`

	// If set, an identifier that should be used to lock the license to a
	// particular site, cluster, etc.
	InstallationID string `json:"installation_id" jsonapi:"attr,installation_id"`

	// The time at which the license was issued
	IssueTime time.Time `json:"issue_time" jsonapi:"attr,issue_time,iso8601"`

	// The time at which the license starts being valid
	StartTime time.Time `json:"start_time" jsonapi:"attr,issue_time,iso8601"`

	// The time after which the license expires
	ExpirationTime time.Time `json:"expiration_time" jsonapi:"attr,expiration_time,iso8601"`

	// The time at which the license ceases to function and can
	// no longer be used in any capacity
	TerminationTime time.Time `json:"termination_time" jsonapi:"attr,termination_time,iso8601"`

	// The product the license is valid for
	Product string `json:"product" jsonapi:"attr,product"`

	// Installation-specific information; feature bools, cluster IDs, etc.
	Flags map[string]interface{} `json:"flags" jsonapi:"attr,flags"`
}

// SignedString returns the signed payload for a given license and private key
func (l *License) SignedString(signer crypto.Signer) (string, error) {
	enc, err := json.Marshal(l)
	if err != nil {
		return "", err
	}

	var signature []byte
	switch signer.(type) {
	case ed25519.PrivateKey:
		signature, err = signer.Sign(rand.Reader, enc, new(crypto.Hash))
		if err != nil {
			return "", err
		}
	default:
		return "", errors.New("unsupported key type")
	}

	sig := fmt.Sprintf("vault:v1:%s", base64.StdEncoding.EncodeToString(signature))
	return EncodeLicense(base64.StdEncoding.EncodeToString(enc), sig), nil
}

// Clone creates a copy of a license
func (l *License) Clone() (*License, error) {
	if l == nil {
		return nil, nil
	}

	licenseCopy, err := copystructure.Copy(l)
	if err != nil {
		return nil, errwrap.Wrapf("error copying license: {{err}}", err)
	}

	return licenseCopy.(*License), nil
}

// Equal safely compares two licenses
func (l *License) Equal(r *License) bool {
	return l.LicenseID == r.LicenseID &&
		l.CustomerID == r.CustomerID &&
		l.InstallationID == r.InstallationID &&
		l.IssueTime.Equal(r.IssueTime) &&
		l.StartTime.Equal(r.StartTime) &&
		l.ExpirationTime.Equal(r.ExpirationTime) &&
		l.Product == r.Product &&
		reflect.DeepEqual(l.Flags, r.Flags)
}

// LicenseManager manages license lifecycle and validation
type LicenseManager struct {
	l sync.RWMutex

	// The public keys valid for signature verification
	pubKeys []crypto.PublicKey

	// Stores channels to notify on license change; this includes expiration
	notificationChannels []chan struct{}

	// Controls when we check for expiration
	expirationTicker        *time.Ticker
	expirationCheckInterval time.Duration

	// Tells the expiration checker to stop
	stopCh chan struct{}

	// The current license information
	license *License
}

// EncodeLicense is a helper function to take the base64-encoded marshalled
// JSON that was round tripped through the signer and the string signature that
// was returned and turn them into a license string that can be validated by
// this library
func EncodeLicense(marshalledB64JSON string, signature string) string {
	payload := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(fmt.Sprintf("%s.%s", marshalledB64JSON, signature)))
	return fmt.Sprintf("%02X%s", 1, payload)
}

// NewLicenseManager creates a new license manager that uses the given public
// key for verification. The pubic key must be a base64-encoded byte slice.
func NewLicenseManager(supplementalPubKeys []string) (*LicenseManager, error) {
	ret := &LicenseManager{
		expirationCheckInterval: defaultExpirationCheckInterval,
	}

	allKeys := append(builtInPubKeys, supplementalPubKeys...)
	for _, pubKey := range allKeys {
		keyBytes, err := base64.StdEncoding.DecodeString(pubKey)
		if err != nil {
			return nil, errwrap.Wrapf("error decoding public key: {{err}}", err)
		}

		if len(keyBytes) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("a public key is the wrong size")
		}

		ret.pubKeys = append(ret.pubKeys, ed25519.PublicKey(keyBytes))
	}

	return ret, nil
}

// Stop tears down the manager; in practice this mostly stops the ticker that
// watches for expiration
func (l *LicenseManager) Stop() {
	l.l.Lock()
	defer l.l.Unlock()
	l.teardown()
}

// SetExpirationCheckInterval sets how often the license manager ticker
// will check the license for exipiration.  This will only affect new license
// registrations.
func (l *LicenseManager) SetExpirationCheckInterval(interval time.Duration) {
	l.l.Lock()
	defer l.l.Unlock()
	l.expirationCheckInterval = interval
}

// Validate checks whether the license is valid by any known public
// key and within its allowed timing. It returns an error if one was
// encountered, or the license and a nil error if the license is valid.
func (l *LicenseManager) Validate(license string) (*License, error) {
	licenseBytes, err := l.validateSignature(license)
	if err != nil {
		return nil, err
	}

	return l.validateLicense(licenseBytes)
}

// RegisterLicense takes in a license string, validates it, and parses
// information out. It notifies any watchers.
func (l *LicenseManager) RegisterLicense(license string) error {
	lic, err := l.Validate(license)
	if err != nil {
		return err
	}
	return l.registerLicense(lic)
}

func (l *LicenseManager) registerLicense(license *License) error {
	// Make a copy of the license
	license, err := license.Clone()
	if err != nil {
		return err
	}

	l.l.Lock()
	defer l.l.Unlock()

	// reset state
	l.teardown()

	l.license = license
	l.expirationTicker = time.NewTicker(l.expirationCheckInterval)
	l.stopCh = make(chan struct{})

	go l.watchTiming()

	l.notifyWatchers()

	return nil
}

// License returns a License object containing the current license
// information. If no license has been read, the object will be nil.  It is
// safe to call this concurrently.
func (l *LicenseManager) License() (*License, error) {
	l.l.RLock()
	defer l.l.RUnlock()

	return l.license.Clone()
}

// RegisterWatcher allows a client to provide a channel to be notified of any
// changes in the license. The current license is also returned, so that the
// caller knows they will get any changes after that version. The given channel
// will be closed when a license change occurs. It is safe to call this
// concurrently.
func (l *LicenseManager) RegisterWatcher(ch chan struct{}) (*License, error) {
	if ch == nil {
		return nil, fmt.Errorf("given notification channel is nil")
	}

	l.l.Lock()
	defer l.l.Unlock()

	l.notificationChannels = append(l.notificationChannels, ch)
	return l.license.Clone()
}

// Performs common teardown logic. The lock must be held prior to calling this.
func (l *LicenseManager) teardown() {
	l.license = nil
	if l.expirationTicker != nil {
		l.expirationTicker.Stop()
		l.expirationTicker = nil
	}
	if l.stopCh != nil {
		close(l.stopCh)
		l.stopCh = nil
	}
}

// Internal method to parse and validate a license. If the license is valid,
// the validated bytes comprising the information JSON is returned and the
// error is nil, otherwise the error describes the problem.
func (l *LicenseManager) validateSignature(license string) ([]byte, error) {
	if len(license) == 0 {
		return nil, fmt.Errorf("empty license data")
	}

	if len(l.pubKeys) == 0 {
		return nil, fmt.Errorf("no public keys")
	}

	// Decode first two bytes as uint8 version number
	var ver uint8
	_, err := fmt.Sscanf(license, "%02X%s", &ver, &license)
	if err != nil {
		return nil, errwrap.Wrapf("error decoding version: {{err}}", err)
	}

	// Validate that we have a known version and react accordingly
	switch ver {
	case 1:
		// B32 decode to get the dot-separated string
		dottedLicense, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(license)
		if err != nil {
			return nil, errwrap.Wrapf("error decoding license: {{err}}", err)
		}

		// Split the dot-separated string into component parts
		splitLicense := strings.Split(string(dottedLicense), ".")
		if len(splitLicense) != 2 {
			return nil, fmt.Errorf("incorrectly formatted license")
		}

		// Split the license string into the information and signature byte
		// sections, and base64-decode them
		licenseBytes, err := base64.StdEncoding.DecodeString(splitLicense[0])
		if err != nil {
			return nil, errwrap.Wrapf("error decoding license information: {{err}}", err)
		}
		splitSig := strings.Split(splitLicense[1], ":")
		if len(splitSig) != 3 {
			return nil, fmt.Errorf("incorrectly formatted signature")
		}
		sigBytes, err := base64.StdEncoding.DecodeString(splitSig[2])
		if err != nil {
			return nil, errwrap.Wrapf("error decoding signature: {{err}}", err)
		}

		for _, pubKey := range l.pubKeys {
			switch pubKey.(type) {
			case ed25519.PublicKey:
				// Validate the signature and return when it's valid
				if ed25519.Verify(pubKey.(ed25519.PublicKey), licenseBytes, sigBytes) {
					return licenseBytes, nil
				}

			default:
				return nil, fmt.Errorf("Unsupported key type for signing version: %d", ver)
			}
		}

		return nil, fmt.Errorf("signature invalid for license; tried %d key(s)", len(l.pubKeys))

	default:
		return nil, fmt.Errorf("Unknown version: %d", ver)
	}
}

// Internal method to parse license bytes and perform any needed validations
func (l *LicenseManager) validateLicense(licenseBytes []byte) (*License, error) {
	lic := new(License)
	if err := json.Unmarshal(licenseBytes, lic); err != nil {
		return nil, errwrap.Wrapf("error parsing JSON license: {{err}}", err)
	}

	// If not set, default the value of termination time to expiration time. This behavior
	// is required for backwards compatibility of licenses issued before termination time
	// was included in the license
	if lic.TerminationTime.IsZero() {
		lic.TerminationTime = lic.ExpirationTime
	}

	now := time.Now()

	var err error
	if lic.StartTime.IsZero() {
		err = multierror.Append(err, fmt.Errorf("license is missing a start time"))
	}
	if lic.StartTime.After(now) {
		err = multierror.Append(err, fmt.Errorf("license is not yet valid"))
	}
	if lic.ExpirationTime.IsZero() {
		err = multierror.Append(err, fmt.Errorf("license is missing an expiration time"))
	}
	if lic.TerminationTime.Before(lic.ExpirationTime) {
		err = multierror.Append(err, fmt.Errorf("license termination time is before expiration time"))
	}
	if lic.TerminationTime.Before(now) {
		err = multierror.Append(err, fmt.Errorf("license is no longer valid"))
	}
	if lic.IssueTime.IsZero() {
		err = multierror.Append(err, fmt.Errorf("license is missing an issue time"))
	}
	if lic.IssueTime.After(now) {
		err = multierror.Append(err, fmt.Errorf("issue time is in the future"))
	}
	if lic.Product == "" {
		err = multierror.Append(err, fmt.Errorf("license is missing a product"))
	}
	if lic.CustomerID == "" {
		err = multierror.Append(err, fmt.Errorf("license is missing a customer ID"))
	}
	if lic.LicenseID == "" {
		err = multierror.Append(err, fmt.Errorf("license is missing a license ID"))
	}

	if err != nil {
		return nil, err
	}
	return lic, nil
}

func (l *LicenseManager) notifyWatchers() {
	for _, ch := range l.notificationChannels {
		close(ch)
	}

	l.notificationChannels = l.notificationChannels[:0]
}

// watchTiming watches for expiration of the license
func (l *LicenseManager) watchTiming() {
	// Resolving locally allows us to nil and/or reset the global value without
	// risking a panic, but we need to read lock.
	l.l.RLock()
	expirationTicker := l.expirationTicker
	stopCh := l.stopCh
	l.l.RUnlock()

	for {
		select {
		case <-expirationTicker.C:
			now := time.Now()
			l.l.Lock()

			// This happens because we've torn down but we hit the expiration
			// ticker before the stop channel, so return
			if l.license == nil {
				l.l.Unlock()
				return
			}

			// If we are before or after the valid license period,
			// immediately clear licensing information
			if now.Before(l.license.StartTime) || now.After(l.license.TerminationTime) {
				l.teardown()
				l.notifyWatchers()
			}
			l.l.Unlock()

		case <-stopCh:
			return
		}
	}
}
