//go:build consulent
// +build consulent

package pbservice

import (
	fuzz "github.com/google/gofuzz"

	"github.com/hashicorp/consul/agent/structs"
)

func randEnterpriseMeta(e *structs.EnterpriseMeta, c fuzz.Continue) {
	e.Namespace = c.RandString()
}
