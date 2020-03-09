// +build consulent

package acl

import (
	"testing"
)

func TestStaticAuthorizerEnt(t *testing.T) {
	t.Parallel()

	t.Run("AllowAll", func(t *testing.T) {
		t.Parallel()

		authz := AllowAll()
		checkAllowNamespaceRead(t, authz, "foo", nil)
		checkAllowNamespaceWrite(t, authz, "foo", nil)
	})

	t.Run("DenyAll", func(t *testing.T) {
		t.Parallel()
		authz := DenyAll()
		checkDenyNamespaceRead(t, authz, "foo", nil)
		checkDenyNamespaceWrite(t, authz, "foo", nil)
	})

	t.Run("ManageAll", func(t *testing.T) {
		t.Parallel()
		authz := ManageAll()
		checkAllowNamespaceRead(t, authz, "foo", nil)
		checkAllowNamespaceWrite(t, authz, "foo", nil)
	})
}
