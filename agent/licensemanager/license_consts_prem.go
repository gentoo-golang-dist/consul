// +build consulent
// +build consulprem

package licensemanager

import "time"

const (
	// temporary license information
	temporaryLicenseStartOffset    = -5 * time.Minute
	temporaryServerLicenseDuration = 30 * 365 * 24 * time.Hour
	temporaryClientLicenseDuration = 30 * 365 * 24 * time.Hour
	temporaryLicensePackage        = "premium"
	temporaryLicenseID             = "permanent"

	LicenseUpdateEvent   = "consul:license-update"
	PerpetualTempLicense = true
)
