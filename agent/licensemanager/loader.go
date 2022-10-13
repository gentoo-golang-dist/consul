//go:build consulent
// +build consulent

package licensemanager

import (
	"fmt"
	"io/ioutil"
	"os"
	"regexp"
)

const (
	LicenseEnvVar     = "CONSUL_LICENSE"
	LicensePathEnvVar = "CONSUL_LICENSE_PATH"
)

func RemoveLicenseNewlines(rawLicense string) string {
	// Customers may receive their license string in a form that will contain
	// newline characters when copied to their clipboard (e.g., PDF).
	// Remove all Unix style (\n) and Windows style (\r\n) newlines
	// within the raw license string.
	re := regexp.MustCompile(`\r?\n`)
	return re.ReplaceAllString(rawLicense, "")
}

func LoadLicense(path string) (string, error) {
	// attempt to load the license from the env var holding a
	// signed license
	if license := os.Getenv(LicenseEnvVar); license != "" {
		return RemoveLicenseNewlines(license), nil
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
		return RemoveLicenseNewlines(string(license)), nil
	}

	return "", nil
}
