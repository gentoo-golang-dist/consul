package licensing

import (
	"fmt"
	"sync"
	"time"
)

var (
	// The default expiration check interval
	defaultExpirationCheckInterval = 30 * time.Second
)

// LicenseManager manages license lifecycle and validation
type LicenseManager struct {
	l sync.RWMutex

	validator *Validator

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

// NewLicenseManager creates a new license manager that uses the given public
// key for verification. The pubic key must be a base64-encoded byte slice.
func NewLicenseManager(validator *Validator) (*LicenseManager, error) {
	ret := &LicenseManager{
		expirationCheckInterval: defaultExpirationCheckInterval,
		validator:               validator,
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
	return l.validator.Validate(license)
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

	go l.watchTiming(l.expirationTicker, l.stopCh)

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

func (l *LicenseManager) notifyWatchers() {
	for _, ch := range l.notificationChannels {
		close(ch)
	}

	l.notificationChannels = l.notificationChannels[:0]
}

// watchTiming watches for expiration of the license
func (l *LicenseManager) watchTiming(expiration *time.Ticker, stopCh chan struct{}) {

	for {
		select {
		case <-expiration.C:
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
