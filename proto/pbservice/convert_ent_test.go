//go:build consulent
// +build consulent

package pbservice

import (
	fuzz "github.com/google/gofuzz"

	"github.com/hashicorp/consul/acl"
)

func randEnterpriseMeta(e *acl.EnterpriseMeta, c fuzz.Continue) {
	e.Namespace = c.RandString()
}
