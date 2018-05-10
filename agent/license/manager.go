package license

import (
   "context"
   "crypto/rand"
   "encoding/base64"
   "fmt"
   "log"
   "time"
   "sync"
   "sync/atomic"

   
   "github.com/hashicorp/go-licensing"
   "golang.org/x/crypto/ed25519"
)

const (
   // product information
   productName = "consul"
)

var (
   builtinPublicKeys = []string{
      // TODO (mkeeler) replace with actual public key
      "2EitE5Si4i74MgWFnJhlkHBc1NxcCMzGFbnc54KdH34=", // mkeeler testing key
   }
)

type licenseLog struct {
   level       string
   message     string
   quietPeriod time.Duration
}

type LicenseManager struct {
   // Expanded/parsed License
   license      *License
   
   // The signed license blob
   signed       atomic.Value
   
   // The current feature set
   features     uint32
   
   // The previous set of features prior to a license changing/expiring
   previousFeatures uint32
   
   // context to pass to the callbacks
   ctx          context.Context 
   invalidateFn func(context.Context, *License, string) error
   propagateFn  func(context.Context, *License, string) error
   
   // internal log watcher that will monitor the expiration of the license
   watcher      *licensing.Watcher

   // Channel used for retrieving the current license in a safe way
   licenseCh    chan *License

   logger       *log.Logger
   
   // prevents multiple SetLicense calls from happening concurrently
   writeLock    sync.Mutex
   
   // channel for synchronizing license manager logging including checking
   logCh        chan *licenseLog
}

type LicensingConfig struct {
   AdditionalPublicKeys    ed25519.PublicKey
   ExpirationCheckInterval time.Duration
   TemporaryLicensePackage string
   Ctx                     context.Context
   InvalidateFn            func(context.Context, *License, string) error
   PropagateFn             func(context.Context, *License, string) error
}

func tempLicense(pkg string) (ed25519.PublicKey, string, error) {
   if pkg == "" {
      pkg = temporaryLicensePackage
   }
   now := time.Now()
   lic := &licensing.License{
      LicenseID:      temporaryLicenseID,
      CustomerID:     temporaryLicenseID,
      IssueTime:      now,
      StartTime:      now.Add(temporaryLicenseStartOffset),
      ExpirationTime: now.Add(temporaryLicenseDuration),
      Product:        productName,
      InstallationID: "*",
      Flags: map[string]interface{}{
         "package": pkg,
         "temporary": true,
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

func NewLicenseManager(logger *log.Logger, conf *LicensingConfig) (*LicenseManager, error) {
   publicKey, signedTemp, err := tempLicense(conf.TemporaryLicensePackage)

   manager := &LicenseManager{
      logger: logger,
      features: 0,
      previousFeatures: 0,
      ctx: conf.Ctx,
      invalidateFn: conf.InvalidateFn,
      propagateFn: conf.PropagateFn,
      licenseCh: make(chan *License),
      logCh: make(chan *licenseLog),
   }
   
   manager.signed.Store("")
   
   keys := []ed25519.PublicKey{publicKey}
   if len(conf.AdditionalPublicKeys) > 0 {
      keys = append(keys, conf.AdditionalPublicKeys)
   }
   
   err = manager.setupWatcher(signedTemp, keys, conf.ExpirationCheckInterval)
   if err != nil {
      return nil, err
   }
   
   return manager, nil
}

func (mgr *LicenseManager) Start(cancelCh <-chan struct{}) {
   logTimes := make(map[string]time.Time)
   for {
      select {
         // send the license to whoever asked for it
         case mgr.licenseCh <- mgr.license:
         // detect updates and override the license
         case lic := <-mgr.watcher.UpdateCh():
            if !mgr.license.Equal(lic) {
               consulLicense, err := NewLicense(lic)
               if err == nil {
                  prev := Features(mgr.features)
                  if !mgr.license.Temporary {
                     // only add previous features for non temp licenses
                     prev.AddFeature(Features(mgr.previousFeatures))
                  }
                  
                  mgr.license = consulLicense
                  
                  // still need atomics for the writes though
                  atomic.StoreUint32(&mgr.previousFeatures, uint32(prev))
                  atomic.StoreUint32(&mgr.features, uint32(consulLicense.Features))
                  mgr.logger.Printf("[INFO] license: Consul license updated")
               } else {
                  // this really shouldn't happen as we will already have validated that the license was
                  // a consul license in the watcher callback func
                  mgr.logger.Printf("[ERR] license: error loading Consul license: %v", err)
               }
            }
         case err := <-mgr.watcher.ErrorCh():
            mgr.logger.Printf("[ERR] license: %s", err.Error())
      
            // blow away our current features
            atomic.StoreUint32(&mgr.features, 0)
            
            if !mgr.license.Temporary && mgr.invalidateFn != nil {
               invalidateErr := mgr.invalidateFn(mgr.ctx, mgr.license, mgr.signed.Load().(string))
               if invalidateErr != nil {
                  mgr.logger.Printf("[ERR] license: Failed to invalidate license: %v", err)
               }
            }
            
            mgr.signed.Store("")
            mgr.license = nil            
         case license := <-mgr.watcher.WarningCh():
            mgr.logger.Printf("[WARN] license: expiration time: %v, time left: %v", license.ExpirationTime.Round(time.Second), license.ExpirationTime.Sub(time.Now()).Round(time.Second))
         case logmsg := <-mgr.logCh:
            lastTime := logTimes[logmsg.message]
            now := time.Now()
            if now.Sub(lastTime) > logmsg.quietPeriod {
               mgr.logger.Printf("[%s] license: %s", logmsg.level, logmsg.message)
               logTimes[logmsg.message] = now
            }
         case <-cancelCh:
            mgr.watcher.Stop()
            return
      }
   }
}

func (mgr *LicenseManager) License() (*License, error) {
   lic := <-mgr.licenseCh
   licenseCopy, err := lic.Clone()
   if err != nil {
      return nil, err
   }
   return licenseCopy, nil
}

func (mgr *LicenseManager) IsWarning(expirationTime time.Time) (bool, time.Duration) {
   return mgr.watcher.IsWarning(expirationTime)
}


func (mgr *LicenseManager) SetLicense(signed string) (*License, error) {
   mgr.writeLock.Lock()
   defer mgr.writeLock.Unlock()
   lic, err := mgr.watcher.SetLicense(signed)
   if err != nil {
      return nil, err
   } else {
      consulLicense, err := NewLicense(lic)
      if err != nil {
         return nil, err
      }
      return consulLicense, nil
   }
}

func (mgr *LicenseManager) Features() Features {
   return Features(atomic.LoadUint32(&mgr.features))
}

func (mgr *LicenseManager) PreviousFeatures() Features {
   return Features(atomic.LoadUint32(&mgr.previousFeatures))
}

func (mgr *LicenseManager) HasFeature(feature Features) bool {
   return mgr.Features().HasFeature(feature)
}

func (mgr *LicenseManager) HadFeature(feature Features) bool {
   return mgr.PreviousFeatures().HasFeature(feature)
}

func (mgr *LicenseManager) FeatureCheck(feature Features, allowPrevious bool, emitLog bool) error {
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

func (mgr *LicenseManager) setupWatcher(initLicense string, additionalPublicKeys []ed25519.PublicKey, expirationCheckInterval time.Duration) error {
   watcherOptions := &licensing.WatcherOptions{
      ProductName: productName,
      InitLicense: initLicense,
      CallbackFunc: mgr.watcherCallback,
      AdditionalPublicKeys:    builtinPublicKeys,
      ExpirationCheckInterval: expirationCheckInterval,
   }
   
   // Add public keys
   for _, key := range additionalPublicKeys {
      watcherOptions.AdditionalPublicKeys = append(watcherOptions.AdditionalPublicKeys, base64.StdEncoding.EncodeToString(key))
   }
   
   watcher, tempLicense, err := licensing.NewWatcher(watcherOptions)
   if err != nil {
      return err
   }
   mgr.watcher = watcher
   
   if mgr.license, err = NewLicense(tempLicense); err != nil {
      return err
   }
   
   mgr.signed.Store(initLicense)
   mgr.features = uint32(mgr.license.Features)
   
   return nil
}

func (mgr *LicenseManager) watcherCallback(lic *licensing.License, signed string) error {
   consulLicense, err := NewLicense(lic)
   if err != nil {
      return err
   }
   
   var ret error = nil
   if !consulLicense.Temporary && mgr.propagateFn != nil {
      ret = mgr.propagateFn(mgr.ctx, consulLicense, signed)
   }
   
   if ret != nil {
      mgr.signed.Store(signed)
   }
   
   return ret
}