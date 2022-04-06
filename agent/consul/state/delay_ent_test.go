//go:build consulent
// +build consulent

package state

import (
	"testing"
	"time"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func TestDelay_Namespaced(t *testing.T) {
	d := NewDelay()
	entMeta := acl.EnterpriseMeta{Namespace: "foo"}

	// An unknown key should have a time in the past.
	if exp := d.GetExpiration("nope", &entMeta); !exp.Before(time.Now()) {
		t.Fatalf("non-existing key should have expiration time in the past")
	}

	// Add a key and set a short expiration.
	now := time.Now()
	delay := 250 * time.Millisecond
	d.SetExpiration("bye", now, delay, &entMeta)
	if exp := d.GetExpiration("bye", &entMeta); !exp.After(now) {
		t.Fatalf("stored expiration '%d' is not after creation time '%d'", exp.UnixNano(), now.UnixNano())
	}
	// Should not be able to get the expiration for a delay in namespace foo when querying a different namespace
	if exp := d.GetExpiration("bye", structs.DefaultEnterpriseMetaInDefaultPartition()); !exp.Before(time.Now()) {
		t.Fatalf("key in different namespace should not exist")
	}

	// Wait for the key to expire and check again.
	time.Sleep(2 * delay)
	if exp := d.GetExpiration("bye", &entMeta); !exp.Before(now) {
		t.Fatalf("stored expiration '%d' is not before creation time '%d'", exp.UnixNano(), now.UnixNano())
	}
}
