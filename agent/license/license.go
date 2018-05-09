package license

import (
  "encoding/json"

  "github.com/hashicorp/go-licensing"
  "github.com/mitchellh/copystructure"
)

// License contains vault specific extensions to the license
type License struct {
  *licensing.License
  Features Features `json:"features"`
}

// NewLicense wraps a general license with vault specific features
func NewLicense(license *licensing.License) (*License, error) {
  flags, err := parseFlags(license.Flags)
  if err != nil {
    return nil, err
  }
  

  return &License{
    License:  license,
    Features: flags.features(),
  }, nil
}

// Clone creates a copy of the license
func (l *License) Clone() (*License, error) {
  lic, err := copystructure.Copy(l)
  if err != nil {
    return nil, err
  }
  licenseCopy := lic.(*License)
  licenseCopy.Features = l.Features
  return licenseCopy, nil
}

// HasFeature if the license has a feature
func (l *License) HasFeature(feature Features) bool {
  return l.Features.HasFeature(feature)
}

type featureFlags struct {
  Add    []string `json:"add"`
  Remove []string `json:"remove"`
}

type flagsRaw struct {
  Package  string `json:"package"`
  Features featureFlags `json:"features"`
}

type flags struct {
  Package Package
  Add     Features
  Remove  Features
}

func parseFlags(flagMap map[string]interface{}) (*flags, error) {
  flagsJSON, err := json.Marshal(flagMap)
  if err != nil {
    return nil, err
  }
  
  var raw flagsRaw
  
  if err:= json.Unmarshal(flagsJSON, &raw); err != nil {
    return nil, err
  }

  addFeatures := Features(0)
  rmFeatures := Features(0)
  pkg, err := PackageFromString(raw.Package)
  if err != nil {
    return nil, err
  }
  
  for _, f := range raw.Features.Add {
    feature, err := FeatureFromString(f)
    if err != nil {
      return nil, err
    }
    addFeatures.AddFeature(feature)
  }
  
  for _, f := range raw.Features.Remove {
    feature, err := FeatureFromString(f)
    if err != nil {
      return nil, err
    }
    rmFeatures.AddFeature(feature)
  }
  
  return &flags{Package: pkg, Add: addFeatures, Remove: rmFeatures}, nil
}

func (f *flags) features() Features {
  resolved := f.Package.Features()
  resolved.AddFeature(f.Add)
  resolved.RemoveFeature(f.Remove)
  return resolved  
}