//go:build consulent
// +build consulent

package acl

import (
	"testing"
)

func TestStaticAuthorizerEnt(t *testing.T) {
	t.Run("AllowAll", func(t *testing.T) {
		authz := AllowAll()
		checkAllowNamespaceRead(t, authz, "foo", nil)
		checkAllowNamespaceWrite(t, authz, "foo", nil)
	})

	t.Run("DenyAll", func(t *testing.T) {
		authz := DenyAll()
		checkDenyNamespaceRead(t, authz, "foo", nil)
		checkDenyNamespaceWrite(t, authz, "foo", nil)
	})

	t.Run("ManageAll", func(t *testing.T) {
		authz := ManageAll()
		checkAllowNamespaceRead(t, authz, "foo", nil)
		checkAllowNamespaceWrite(t, authz, "foo", nil)
	})
}
