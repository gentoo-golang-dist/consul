//go:build consulent
// +build consulent

package licensemanager

import (
	"fmt"
	"io/ioutil"
	"os"
)

const (
	LicenseEnvVar     = "CONSUL_LICENSE"
	LicensePathEnvVar = "CONSUL_LICENSE_PATH"
)

func LoadLicense(path string) (string, error) {
	// attempt to load the license from the env var holding a
	// signed license
	if license := os.Getenv(LicenseEnvVar); license != "" {
		return license, nil
	}

	// override the license path using the env var
	if licensePath := os.Getenv(LicensePathEnvVar); licensePath != "" {
		path = licensePath
	}

	// read the license from the path
	if path != "" {
		license, err := ioutil.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("error reading from license file %q: %w", path, err)
		}
		return string(license), nil
	}

	return "", nil
}
