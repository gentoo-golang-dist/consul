package license

import (
  "encoding/json"
  "fmt"

  licensing "github.com/hashicorp/go-licensing"
  "github.com/mitchellh/copystructure"
)

// License contains vault specific extensions to the license
type License struct {
  *licensing.License
  features Features
}

// NewLicense wraps a general license with vault specific features
func NewLicense(license *licensing.License) (*License, error) {
  // Marshal to JSON to use the custom Unmarshallers to populate
  // the Features
  flagsRaw, err := json.Marshal(license.Flags)
  if err != nil {
    return nil, err
  }

  // Populate the LicenseFlags struct
  var flags flags
  if err := json.Unmarshal(flagsRaw, &flags); err != nil {
    return nil, err
  }

  return &License{
    License:  license,
    features: flags.features,
  }, nil
}

// Clone creates a copy of the license
func (l *License) Clone() (*License, error) {
  lic, err := copystructure.Copy(l)
  if err != nil {
    return nil, err
  }
  licenseCopy := lic.(*License)
  licenseCopy.features = l.features
  return licenseCopy, nil
}

// HasFeature if the license has a feature
func (l *License) HasFeature(feature Features) bool {
  return l.features.HasFeature(feature)
}

// Features returns the licensing feature bitmask
func (l *License) Features() Features {
  return l.features
}

type flagsRaw struct {
  Package  string    `json:"package"`
  Features *features `json:"features"`
}

type flags struct {
  flagsRaw
  features Features
}

// UnmarshalJSON is a custom unmarshaller for LicenseFlags
func (f *flags) UnmarshalJSON(data []byte) error {
  if err := json.Unmarshal(data, &f.flagsRaw); err != nil {
    return err
  }

  pkg, err := PackageFromString(f.Package)
  if err != nil {
    return err
  }

  f.features.AddFeature(pkg.Features())
  if f.Features != nil {
    f.features.AddFeature(f.Features.add)
    f.features.RemoveFeature(f.Features.remove)
  }
  return nil
}

// FeaturesRaw is the feature struct in the license flags
type featuresRaw struct {
  Add    []string `json:"add"`
  Remove []string `json:"remove"`
}

// Features contains the modifications from the package
type features struct {
  featuresRaw
  add    Features
  remove Features
}

// UnmarshalJSON is a custom unmarshaller for Features
func (f *features) UnmarshalJSON(data []byte) error {
  if err := json.Unmarshal(data, &f.featuresRaw); err != nil {
    return err
  }
  for _, a := range f.Add {
    feature, err := FeatureFromString(a)
    if err != nil {
      return err
    }

    f.add.AddFeature(feature)
  }
  for _, r := range f.Remove {
    feature, err := FeatureFromString(r)
    if err != nil {
      return err
    }

    f.remove.AddFeature(feature)
  }
  return nil
}