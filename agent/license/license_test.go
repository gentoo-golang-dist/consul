package license

import (
   "encoding/json"
   "testing"
   "time"
   "github.com/stretchr/testify/require"

   licensing "github.com/hashicorp/go-licensing"
)

func TestLicense_FlagsMarshal(t *testing.T) {
   licenseFlagsRaw := map[string]interface{}{
      "package": "none",
      "features": map[string]interface{}{
         "add": []string{"Automated Backups"},
      },
   }

   flagsJSON, err := json.Marshal(licenseFlagsRaw)
   require.NoError(t, err)

   flags := new(flags)
   require.NoError(t, json.Unmarshal(flagsJSON, flags))

   require.True(t, flags.features.HasFeature(FeatureAutoBackups))
   require.False(t, flags.features.HasFeature(FeatureAutoUpgrades))
   
   lic, err := NewLicense(&licensing.License{Flags: licenseFlagsRaw})
   require.NoError(t, err)
   require.Len(t, lic.Features().List(), 1)

   licenseFlagsRaw = map[string]interface{}{
      "package": "none",
      "features": map[string]interface{}{
         "add": []string{"not-a-feature"},
      },
   }
   flagsJSON, err = json.Marshal(licenseFlagsRaw)
   require.NoError(t, err)
   require.Error(t, json.Unmarshal(flagsJSON, flags))

   licenseFlagsRaw = map[string]interface{}{
      "package": "not-a-package",
      "features": map[string]interface{}{
         "add": []string{""},
      },
   }
   
   flagsJSON, err = json.Marshal(licenseFlagsRaw)
   require.NoError(t, err)

   require.Error(t, json.Unmarshal(flagsJSON, flags))

   _, err = NewLicense(&licensing.License{Flags: licenseFlagsRaw})
   require.Error(t, err)
}

func TestLicense_HasFeature(t *testing.T) {
   tempLicense := &licensing.License{
      LicenseID:      "test",
      CustomerID:     "test",
      IssueTime:      time.Now(),
      StartTime:      time.Now(),
      ExpirationTime: time.Now().Add(1 * time.Hour),
      Product:        "consul",
      Flags: map[string]interface{}{
         "package": "none",
         "features": map[string]interface{}{
            "add": []string{"Automated Backups", "Automated Upgrades"},
         },
      },
   }

   l, err := NewLicense(tempLicense)
   require.NoError(t, err)
   
   require.False(t, l.HasFeature(FeatureReadScalability))
   require.True(t, l.HasFeature(FeatureAutoBackups))
}

func TestLicense_HasFeatureAddRemove(t *testing.T) {
   tempLicense := &licensing.License{
      LicenseID:      "test",
      CustomerID:     "test",
      IssueTime:      time.Now(),
      StartTime:      time.Now(),
      ExpirationTime: time.Now().Add(1 * time.Hour),
      Product:        "consul",
      Flags: map[string]interface{}{
         "package": "pro",
         "features": map[string]interface{}{
            "add":    []string{"Advanced Network Federation"},
            "remove": []string{"Automated Backups"},
         },
      },
   }

   l, err := NewLicense(tempLicense)
   require.NoError(t, err)
   
   // pro but removed
   require.False(t, l.HasFeature(FeatureAutoBackups))
   // not pro but added
   require.True(t, l.HasFeature(FeatureAdvancedFederation))
   // in Pro package
   require.True(t, l.HasFeature(FeatureNetworkSegments))
   // not pro
   require.False(t, l.HasFeature(FeatureRedundancyZone))
}