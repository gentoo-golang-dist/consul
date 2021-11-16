//go:build consulent && consuldev
// +build consulent,consuldev

package licensemanager

const (
	devPublicKey = "OKfAGKf5G6i3eVrNc96f+tlyCQOZrEHjFbZ6AF+Uooc="
)

func init() {
	builtinPublicKeys = append(builtinPublicKeys, devPublicKey)
}
