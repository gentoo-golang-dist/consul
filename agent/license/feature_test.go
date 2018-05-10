package license

import (
   "encoding/json"
   "testing"
   "github.com/stretchr/testify/require"
)

func Test_Features(t *testing.T) {
   a := allFeatures()
   
   expected_features := []Features{
      FeatureAutoBackups,
      FeatureAutoUpgrades,
      FeatureReadScalability,
      FeatureNetworkSegments,
      FeatureRedundancyZone,
      FeatureAdvancedFederation,
   }
   
   for _, f := range expected_features {
      require.Truef(t, a.HasFeature(f), "Should have %s feature", f.String())
   }
   
   ls := a.List()
   require.Len(t, ls, len(expected_features))
   
   a.RemoveFeature(FeatureAdvancedFederation)
   a.RemoveFeature(FeatureRedundancyZone)
   
   require.Falsef(t, a.HasFeature(FeatureAdvancedFederation), "Should not have %s feature", FeatureAdvancedFederation.String())
   require.Falsef(t, a.HasFeature(FeatureRedundancyZone), "Should not have %s feature", FeatureRedundancyZone.String())

   a.AddFeature(FeatureRedundancyZone)
   require.Truef(t, a.HasFeature(FeatureRedundancyZone), "Should have %s feature", FeatureRedundancyZone.String())

   
   ls = a.List()
   require.Contains(t, ls, FeatureRedundancyZone)
   require.NotContains(t, ls, FeatureAdvancedFederation)
   
   ls = allFeatures().List()

   for i, feature := range allFeatures().List() {
      require.NotEqualf(t, feature.String(), "Unknown", "No label for feature #%d", i)
   }
}

func Test_FeatureString(t *testing.T) {

   for _, feature := range allFeatures().List() {
      f, err := FeatureFromString(feature.String())
      require.NoError(t, err)
      require.Equal(t, feature, f)
   }

   _, err := FeatureFromString("some made up feature")
   require.Error(t, err)

   require.Equal(t, Features(100).String(), "Unknown")
}

func TestFeature_JsonMarshal(t *testing.T) {
   features := FeatureNetworkSegments | FeatureAdvancedFederation
   featuresJSON, err := json.Marshal(&features)
   require.NoError(t, err)
   require.Equal(t, "[\"Network Segments\",\"Advanced Network Federation\"]", string(featuresJSON))
   
   var decFeatures Features
   require.NoError(t, json.Unmarshal(featuresJSON, &decFeatures))
   
   require.Equal(t, decFeatures, features)
   
}