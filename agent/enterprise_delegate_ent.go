// +build consulent

package agent

type enterpriseDelegate interface {
	NotifyLicenseUpdate()
}
