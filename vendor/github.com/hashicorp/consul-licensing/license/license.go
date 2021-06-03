package license

import (
	"bytes"
	"encoding/json"

	"github.com/hashicorp/go-licensing/v2"
	"github.com/mitchellh/copystructure"
)

// License contains Consul specific extensions to the license
type License struct {
	*licensing.License
	Package   Package  `json:"-"`
	Modules   Modules  `json:"-"`
	Features  Features `json:"features"`
	Temporary bool     `json:"temporary"`
}

// NewLicense wraps a general license with Consul specific features
func NewLicense(license *licensing.License) (*License, error) {
	flags, err := parseFlags(license.Flags)
	if err != nil {
		return nil, err
	}

	return &License{
		License:   license,
		Package:   flags.Package,
		Modules:   flags.Modules,
		Features:  flags.features(),
		Temporary: flags.Temporary,
	}, nil
}

func (lic *License) ToMap() map[string]string {
	m := make(map[string]string)
	if lic != nil {
		m["id"] = lic.LicenseID
		m["customer"] = lic.CustomerID
		m["install_id"] = lic.InstallationID
		m["issue_time"] = lic.IssueTime.String()
		m["start_time"] = lic.StartTime.String()
		m["expiration_time"] = lic.ExpirationTime.String()
		m["product"] = lic.Product
		if pkg, ok := lic.Flags["package"].(string); ok {
			m["package"] = pkg
		}

		modules := ""
		first := true
		for _, m := range lic.Modules {
			if !first {
				modules += ", "
			} else {
				first = false
			}

			modules += m.DisplayString()
		}
		m["modules"] = modules

		features := ""
		first = true

		for _, f := range lic.Features.List() {
			if !first {
				features += ", "
			} else {
				first = false
			}
			features += f.String()
		}
		m["features"] = features
	}

	return m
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
	Modules   Modules      `json:"modules"`
	Package   Package      `json:"package"`
	Features  featureFlags `json:"features"`
	Temporary bool         `json:"temporary"`
}

type Flags struct {
	Package   Package
	Modules   Modules
	Add       Features
	Remove    Features
	Temporary bool
}

func parseFlags(flagMap map[string]interface{}) (*Flags, error) {
	flagsJSON, err := json.Marshal(flagMap)
	if err != nil {
		return nil, err
	}

	var raw flagsRaw
	if err := strictUnmarshal(flagsJSON, &raw); err != nil {
		return nil, err
	}

	addFeatures := Features(0)
	rmFeatures := Features(0)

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

	return &Flags{Package: raw.Package, Modules: raw.Modules, Add: addFeatures, Remove: rmFeatures, Temporary: raw.Temporary}, nil
}

func (f *Flags) features() Features {
	// With the platform + modules licensing, auto backups and upgrades are a part of the platform
	resolved := FeatureAutoBackups | FeatureAutoUpgrades | f.Package.Features() | f.Modules.Features()

	resolved.AddFeature(f.Add)
	resolved.RemoveFeature(f.Remove)
	return resolved
}

// strictUnmarshal uses io.Reader to use json.Decoder to disallow unknown fields
func strictUnmarshal(data []byte, v interface{}) error {
	reader := bytes.NewReader(data)
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	return decoder.Decode(v)
}
