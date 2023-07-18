//go:build consulent
// +build consulent

package gateways

import (
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/stretchr/testify/require"
)

func getOrCreateNamespace(t *testing.T, client *api.Client) string {
	t.Helper()
	nsName := generateNamespaceName()
	if nsName != "" {
		ns := &api.Namespace{Name: nsName}
		_, _, err := client.Namespaces().Create(ns, nil)
		require.NoError(t, err)
	}
	return nsName
}

func generateNamespaceName() string {
	return randomName("ns", 16)
}

func generatePartitionName() string {
	return randomName("part", 16)
}
