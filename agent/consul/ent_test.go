//go:build consulent
// +build consulent

package consul

import (
	"flag"
	"testing"
)

var entTests *bool = flag.Bool("no-enterprise", false, "Flag to disable running enterprise only tests.")

func maybeSkipEntTest(t *testing.T) {
	if entTests != nil && *entTests {
		t.Skip("Skipping because enterprise tests are disabled")
	}
}
