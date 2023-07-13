//go:build consulent
// +build consulent

package config

import "time"

const (
	defaultLicensePollBaseTime   = 6 * time.Hour
	defaultLicensePollMaxTime    = 24 * time.Hour
	defaultLicenseUpdateBaseTime = time.Minute
	defaultLicenseUpdateMaxTime  = 20 * time.Minute
)

// DefaultEnterpriseSource returns the consul agent configuration for enterprise mode.
// These can be overridden by the user and therefore this source should be merged in the
// head and processed before user configuration.
func DefaultEnterpriseSource() Source {
	return LiteralSource{
		Name: "enterprise-defaults",
		Config: Config{
			DNS: DNS{
				PreferNamespace: ptrBool(false),
			},
		},
	}
}

func ptrBool(v bool) *bool {
	return &v
}

// OverrideEnterpriseSource returns the consul agent configuration for the enterprise mode.
// This should be merged in the tail after the DefaultConsulSource.
func OverrideEnterpriseSource() Source {
	return LiteralSource{
		Name: "enterprise-overrides",
		Config: Config{
			DisableUpdateCheck:    ptrBool(true),
			LicensePollBaseTime:   strPtr(defaultLicensePollBaseTime.String()),
			LicensePollMaxTime:    strPtr(defaultLicensePollMaxTime.String()),
			LicenseUpdateBaseTime: strPtr(defaultLicenseUpdateBaseTime.String()),
			LicenseUpdateMaxTime:  strPtr(defaultLicenseUpdateMaxTime.String()),
		},
	}
}
