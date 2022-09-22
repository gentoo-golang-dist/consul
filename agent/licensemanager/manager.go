//go:build consulent
// +build consulent

package licensemanager

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-licensing/v3"
)

const (
	// ProductName is the string to use for matching a license with Consul
	ProductName = "consul"

	// defaultExpirationCheckInterval is how often we check if the license has expired.
	defaultExpirationCheckInterval = 30 * time.Second
)

var (
	// builtinLicenseSigned will be non-empty if this is a pro/prem build with an embedded license
	builtinLicenseSigned string

	// builtinPublicKeys is the list of public keys to validate a signed license
	builtinPublicKeys = []string{
		"mP7CYlXOqUs641EuzMQb2xrnxuaHCZWS0aiTh087T+U=", // Production Key"
	}
)

type licenseLog struct {
	level       string
	message     string
	quietPeriod time.Duration
}

type LicenseManager struct {
	configured bool

	// Expanded/parsed License
	license *license.License

	// The signed license blob
	signed atomic.Value

	// The current feature set
	features uint32

	// The previous set of features prior to a license changing/expiring
	previousFeatures uint32

	// internal log watcher that will monitor the expiration of the license
	watcher *licensing.Watcher

	// validator is the licensing validator configured with all the necessary
	// consul tweaks
	validator *licensing.Validator

	// logger is the logger for use by the license manager
	logger hclog.Logger

	// channel for synchronizing license manager logging including checking
	logCh chan *licenseLog

	// errorFn is used to notify the application that the license termination
	// time has been reached
	errorFn ErrorFunc

	// udpateFn is used to notify the application that the license was updated.
	updateFn UpdateFunc

	// LicensingConfig is embedded so that we can store all the configuration
	config LicensingConfig

	// shutdown will cancel the context of the running license manager
	shutdown context.CancelFunc

	// running indicates whether this license manager is currently running
	running bool

	// lock protects the shutdown and running fields as well as the stored
	// licenses
	lock sync.Mutex
}

// ErrorFunc is the function type used as a callback for when the license termination
// time has been reached
type ErrorFunc func(error)

// UpdateFn is the function type used as a callback for when the license is updated.
// The parameters are:
// 1. the fully parsed license
// 2. the signed license blob
// 3. whether the license is the builtin license
type UpdateFunc func(*license.License, string, bool)

type LicensingConfig struct {
	AdditionalPublicKey     ed25519.PublicKey
	ExpirationCheckInterval time.Duration
	TemporaryLicensePackage string
	BuildDate               time.Time
}

func New(logger hclog.Logger, conf *LicensingConfig) (*LicenseManager, error) {
	if conf == nil {
		conf = &LicensingConfig{
			ExpirationCheckInterval: defaultExpirationCheckInterval,
		}
	}

	keys := make([]string, 0)
	keys = append(keys, builtinPublicKeys...)
	if len(conf.AdditionalPublicKey) > 0 {
		keys = append(keys, base64.StdEncoding.EncodeToString(conf.AdditionalPublicKey))
	}

	opts := licensing.ValidatorOptions{
		StringKeys:      keys,
		ProductName:     ProductName,
		InstallationID:  "",
		ExtraValidation: ValidateConsulLicense,
		BuildDate:       conf.BuildDate,
	}

	validator, err := licensing.NewValidatorFromOptions(opts)

	if err != nil {
		return nil, err
	}

	manager := &LicenseManager{
		logger:           logger.Named(logging.License),
		features:         0,
		previousFeatures: 0,
		logCh:            make(chan *licenseLog),
		config:           *conf,
		validator:        validator,
	}

	return manager, nil
}

// Configure sets up the initial license and the callbacks needed for operation. This method is NOT safe
// to call multiple times nor safe to call concurrently
func (mgr *LicenseManager) Configure(initialLicense string, errorFn ErrorFunc, updateFn UpdateFunc) (*license.License, error) {
	if mgr.configured {
		return nil, fmt.Errorf("already configured")
	}

	if initialLicense == "" {
		if BuiltinLicense {
			initialLicense = builtinLicenseSigned
		} else {
			return nil, fmt.Errorf("a Consul Enterprise license must be specified when configuring the license manager")
		}
	}

	mgr.signed.Store("")
	mgr.configured = true

	mgr.errorFn = errorFn
	mgr.updateFn = updateFn

	if err := mgr.setupWatcher(initialLicense); err != nil {
		return nil, err
	}

	return mgr.license, nil
}

func (mgr *LicenseManager) Run(ctx context.Context) error {
	if !mgr.configured {
		return fmt.Errorf("license manager started before being configured")
	}

	mgr.lock.Lock()
	if mgr.running {
		return fmt.Errorf("license manager is already running")
	}

	doneCtx, cancel := context.WithCancel(ctx)

	mgr.running = true
	mgr.shutdown = cancel
	mgr.lock.Unlock()

	defer func() {
		mgr.lock.Lock()
		mgr.running = false
		mgr.shutdown = nil
		mgr.lock.Unlock()
	}()

	logTimes := make(map[string]time.Time)
	for {
		select {
		// detect updates and override the license
		case lic := <-mgr.watcher.UpdateCh():
			if mgr.license == nil || !mgr.license.Equal(lic) {
				consulLicense, err := license.NewLicense(lic)
				if err == nil {
					prev := license.Features(mgr.features)
					if mgr.license == nil || !mgr.license.Temporary {
						// only add previous features for non temp licenses
						prev.AddFeature(license.Features(mgr.previousFeatures))
					}

					mgr.setLicense(consulLicense)

					// still need atomics for the writes though
					atomic.StoreUint32(&mgr.previousFeatures, uint32(prev))
					atomic.StoreUint32(&mgr.features, uint32(consulLicense.Features))
					mgr.logger.Info("Consul license updated")

					if mgr.updateFn != nil {
						signed, builtin := mgr.SignedLicense()
						// we don't propagate the builtin license
						mgr.updateFn(consulLicense, signed, builtin)
					}
				} else {
					// this really shouldn't happen as we will already have validated that the license was
					// a consul license in the watcher callback func
					mgr.logger.Error("error loading Consul license", "error", err)
				}
			}

		case err := <-mgr.watcher.ErrorCh():
			// This only happens after the hard termination time has been reached
			mgr.logger.Error("licensing error ", "error", err.Error())

			// blow away our current features
			atomic.StoreUint32(&mgr.features, 0)

			if mgr.errorFn != nil {
				mgr.errorFn(fmt.Errorf("licensing error: %w", err))
			}

			mgr.signed.Store("")
			mgr.setLicense(nil)

			// no more license management - we are going to shutdown
			return err
		case license := <-mgr.watcher.WarningCh():
			// the license is emitted over the warning chan when its close to or has expired.
			if license.ExpirationTime.After(time.Now()) {
				mgr.logger.Warn("license close to expiration",
					"expiration_time", license.ExpirationTime.Round(time.Second),
					"time_left", license.ExpirationTime.Sub(time.Now()).Round(time.Second).String(),
				)
			} else {
				mgr.logger.Error("license expired", "expiration_time", license.ExpirationTime.Round(time.Second))
			}

		case logmsg := <-mgr.logCh:
			mgr.logMessage(logTimes, logmsg)
		case <-doneCtx.Done():
			mgr.watcher.Stop()
			return nil
		}
	}
}

func (mgr *LicenseManager) License() (*license.License, error) {
	mgr.lock.Lock()
	defer mgr.lock.Unlock()
	licenseCopy, err := mgr.license.Clone()
	if err != nil {
		return nil, err
	}
	return licenseCopy, nil
}

// SignedLicense will return the signed license blob along with whether
// the license is a builtin license
func (mgr *LicenseManager) SignedLicense() (string, bool) {
	lic := mgr.signed.Load().(string)
	return lic, lic == builtinLicenseSigned
}

func (mgr *LicenseManager) IsWarning(expirationTime time.Time) (bool, time.Duration) {
	return mgr.watcher.IsWarning(expirationTime)
}

func (mgr *LicenseManager) SetLicense(signed string) (*license.License, error) {
	// validate and set the license
	lic, err := mgr.watcher.SetLicense(signed)

	if err != nil {
		return nil, err
	}

	// wrap the go-licensing license with our own
	consulLicense, err := license.NewLicense(lic)
	if err != nil {
		return nil, err
	}
	return consulLicense, nil
}

// ResetLicense will unset any license and return the license back
// to the license built in to the binary. This function is guaranteed
// to fail if the build does not support builtin licenses
func (mgr *LicenseManager) ResetLicense() (*license.License, error) {
	if !BuiltinLicense {
		return nil, fmt.Errorf("builtin licenses are unsupported")
	}
	return mgr.SetLicense(builtinLicenseSigned)
}

func (mgr *LicenseManager) Features() license.Features {
	return license.Features(atomic.LoadUint32(&mgr.features))
}

func (mgr *LicenseManager) PreviousFeatures() license.Features {
	return license.Features(atomic.LoadUint32(&mgr.previousFeatures))
}

func (mgr *LicenseManager) HasFeature(feature license.Features) bool {
	return mgr.Features().HasFeature(feature)
}

func (mgr *LicenseManager) HadFeature(feature license.Features) bool {
	return mgr.PreviousFeatures().HasFeature(feature)
}

func (mgr *LicenseManager) FeatureCheck(feature license.Features, allowPrevious bool, emitLog bool) error {
	if mgr.HasFeature(feature) {
		return nil
	}

	err := fmt.Errorf("Feature \"%s\" is unlicensed", feature.String())

	if emitLog {
		mgr.logCh <- &licenseLog{message: err.Error(), level: "WARN", quietPeriod: time.Minute * 5}
	}

	if allowPrevious && mgr.HadFeature(feature) {
		return nil
	}

	return err
}

func (mgr *LicenseManager) setupWatcher(initLicense string) error {
	watcherOptions := &licensing.WatcherOptions{
		Validator:               mgr.validator,
		InitLicense:             initLicense,
		CallbackFunc:            mgr.watcherCallback,
		ExpirationCheckInterval: mgr.config.ExpirationCheckInterval,
	}

	watcher, parsedLicense, err := licensing.NewWatcher(watcherOptions)
	if err != nil {
		return err
	}
	mgr.watcher = watcher

	if mgr.license, err = license.NewLicense(parsedLicense); err != nil {
		return err
	}

	mgr.signed.Store(initLicense)
	mgr.features = uint32(mgr.license.Features)

	return nil
}

func (mgr *LicenseManager) setLicense(lic *license.License) {
	mgr.lock.Lock()
	defer mgr.lock.Unlock()
	mgr.license = lic
}

func (mgr *LicenseManager) watcherCallback(lic *licensing.License, signed string) error {
	_, err := license.NewLicense(lic)
	if err != nil {
		return err
	}

	mgr.signed.Store(signed)

	return nil
}

func ValidateConsulLicense(lic *licensing.License) error {
	_, err := license.NewLicense(lic)
	return err
}

func (mgr *LicenseManager) logMessage(logTimes map[string]time.Time, logmsg *licenseLog) {
	lastTime := logTimes[logmsg.message]
	now := time.Now()
	if now.Sub(lastTime) > logmsg.quietPeriod {
		switch logging.LevelFromString(logmsg.level) {
		case hclog.Trace:
			mgr.logger.Trace(logmsg.message)
		case hclog.Debug:
			mgr.logger.Debug(logmsg.message)
		case hclog.Info:
			mgr.logger.Info(logmsg.message)
		case hclog.Warn:
			mgr.logger.Warn(logmsg.message)
		case hclog.Error:
			mgr.logger.Error(logmsg.message)
		default:
			mgr.logger.Info(logmsg.message)
		}

		logTimes[logmsg.message] = now
	}
}

func (mgr *LicenseManager) Shutdown() {
	mgr.lock.Lock()
	defer mgr.lock.Unlock()

	if !mgr.running {
		return
	}

	mgr.shutdown()
}
