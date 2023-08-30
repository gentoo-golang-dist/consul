//go:build consulent
// +build consulent

package version

func init() {
	// https://semver.org/#spec-item-10
	VersionMetadata = "ent"
}
