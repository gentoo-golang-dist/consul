// +build consulprem

package license

import "time"

const (
	// temporary license information
	temporaryLicenseStartOffset = -5 * time.Minute
	temporaryLicenseDuration    = 30 * 365 * 24 * time.Hour
	temporaryLicensePackage     = "premium"
	temporaryLicenseID          = "permanent"

	LicenseUpdateEvent   = "consul:license-update"
	PerpetualTempLicense = true
)
