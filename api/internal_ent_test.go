//go:build consulent
// +build consulent

package api

import (
	"testing"
)

func TestAPI_Internal_UpdateServiceVirtualIP_Enterprise(t *testing.T) {
	t.Parallel()
	doTest_Internal_AssignServiceVirtualIP(t, &WriteOptions{
		Namespace: "myns",
		Partition: "mypart",
	})
}
