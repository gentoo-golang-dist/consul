package license

import (
   "context"
   "crypto/rand"
   "encoding/base64"
   "log"
   "time"
   "sync/atomic"

   
   licensing "github.com/hashicorp/go-licensing"
   "golang.org/x/crypto/ed25519"
)

const (
   // product information
   productName = "consul"
   
   // temporary license information
   temporaryLicenseStartOffset = -5 * time.Minute
   temporaryLicenseDuration    = 30 * time.Minute
   temporaryLicensePackage     = "premium"
   temporaryLicenseID          = "temporary"
)

var (
   builtinPublicKeys = []string{
      // TODO (mkeeler) replace with actual public key
      "2EitE5Si4i74MgWFnJhlkHBc1NxcCMzGFbnc54KdH34=", // mkeeler testing key
   }
)

type LicenseManager struct {
   // Expanded/parsed License
   license      *License
   
   // The signed license blob
   signed       string
   
   // The current feature set
   features     uint32
   
   // The previous set of features prior to a license changing/expiring
   featuresLast uint32
   
   // context to pass to the callbacks
   ctx          context.Context 
   invalidateFn func(context.Context, *License, string) error
   propagateFn  func(context.Context, *License, string) error
   
   // internal log watcher that will monitor the expiration of the license
   watcher      *licensing.Watcher

   // Channel used for retrieving the current license in a safe way
   licenseCh    chan *License

   logger       *log.Logger
   
   // flag to denote whether this is a temporary license
   temporary    bool
}

type LicensingConfig struct {
   AdditionalPublicKeys    ed25519.PublicKey
   ExpirationCheckInterval time.Duration
   TempExpiration          time.Duration
   Ctx                     context.Context
   InvalidateFn            func(context.Context, *License, string) error
   PropagateFn             func(context.Context, *License, string) error
}

func tempLicense(tempExpiration time.Duration) (ed25519.PublicKey, string, error) {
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
         "package": temporaryLicensePackage,
      },
   }
   
   if tempExpiration != 0 {
      lic.ExpirationTime = now.Add(tempExpiration)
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
   publicKey, signedTemp, err := tempLicense(conf.TempExpiration)

   manager := &LicenseManager{
      logger: logger,
      features: 0,
      featuresLast: 0,
      ctx: conf.Ctx,
      invalidateFn: conf.InvalidateFn,
      propagateFn: conf.PropagateFn,
      licenseCh: make(chan *License),
      temporary: true,
   }
   
   keys := []ed25519.PublicKey{publicKey}
   if len(conf.AdditionalPublicKeys) > 0 {
      keys = append(keys, conf.AdditionalPublicKeys)
   }
   
   err = manager.setupWatcher(signedTemp, keys, conf.ExpirationCheckInterval)
   if err != nil {
      return nil, err
   }
   
   _, dur := manager.IsWarning(manager.license.ExpirationTime)
   manager.logger.Printf("[WARN] Temporary license will expire in %v", dur.Round(time.Second))
   return manager, nil
}

func (mgr *LicenseManager) Start(cancelCh <-chan struct{}) {
   for {
      select {
         // send the license to whoever asked for it
         case mgr.licenseCh <- mgr.license:
         // detect updates and override the license
         case lic := <-mgr.watcher.UpdateCh():
            consulLicense, err := NewLicense(lic)
            if err == nil {
               mgr.license = consulLicense
               atomic.StoreUint32(&mgr.features, uint32(consulLicense.Features()))
               mgr.logger.Printf("[INFO] license: Consul license updated: %s", consulLicense.LicenseID)
            } else {
               // this really shouldn't happen as we will already have validated that the license was
               // a consul license in the watcher callback func
               mgr.logger.Printf("[ERR] license: error loading Consul license: %v", err)
            }
         case err := <-mgr.watcher.ErrorCh():
            mgr.logger.Printf("[ERR] license: %s", err.Error())
      
            // move current features to featuresLast
            atomic.StoreUint32(&mgr.featuresLast, atomic.LoadUint32(&mgr.features))
            // blow away our current features
            atomic.StoreUint32(&mgr.features, 0)
            
            if !mgr.temporary && mgr.invalidateFn != nil {
               invalidateErr := mgr.invalidateFn(mgr.ctx, mgr.license, mgr.signed)
               if invalidateErr != nil {
                  mgr.logger.Printf("[ERR] license: Failed to invalidate license: %v", err)
               }
            }
            
            mgr.signed = ""
            mgr.license = nil            
         case license := <-mgr.watcher.WarningCh():
            mgr.logger.Printf("[WARN] license: expiration time: %v, time left: %v", license.ExpirationTime.Round(time.Second), license.ExpirationTime.Sub(time.Now()).Round(time.Second))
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


func (mgr *LicenseManager) SetLicense(signed string) error {
   old := mgr.temporary
   mgr.temporary = false
   _, err := mgr.watcher.SetLicense(signed)
   if err != nil {
      mgr.temporary = old
   }
   return err
}

func (mgr *LicenseManager) Features() Features {
   return Features(mgr.features)
}

func (mgr *LicenseManager) PreviousFeatures() Features {
   return Features(atomic.LoadUint32(&mgr.featuresLast))
}

func (mgr *LicenseManager) HasFeature(feature Features) bool {
   return mgr.Features().HasFeature(feature)
}

func (mgr *LicenseManager) HadFeature(feature Features) bool {
   return mgr.PreviousFeatures().HasFeature(feature)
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
   
   mgr.signed = initLicense
   mgr.features = uint32(mgr.license.Features())
   
   return nil
}

func (mgr *LicenseManager) watcherCallback(lic *licensing.License, signed string) error {
   consulLicense, err := NewLicense(lic)
   if err != nil {
      return err
   }
   
   var ret error = nil
   if !mgr.temporary && mgr.propagateFn != nil {
      ret = mgr.propagateFn(mgr.ctx, consulLicense, signed)
   }
   
   if ret != nil {
      mgr.signed = signed
   }
   
   return ret
}