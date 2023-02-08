//go:build consulent
// +build consulent

package agent

type enterpriseDelegate interface {
	// NotifyLicenseUpdate notifies the delegate that the license has been updated
	NotifyLicenseUpdate()
	// LicenseCheck requests that the delegate check for licensed feature utilization
	LicenseCheck()
}
