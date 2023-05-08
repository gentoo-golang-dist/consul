//go:build consulent
// +build consulent

package keyring

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKeyringCommand_Enterprise_poolName(t *testing.T) {
	require.Equal(t, "dc1 (LAN):\n", poolName("dc1", false, "", ""))
	require.Equal(t, "dc1 (LAN):\n", poolName("dc1", false, "default", ""))
	require.Equal(t, "dc1 (LAN) [segment1]:\n", poolName("dc1", false, "", "segment1"))
	require.Equal(t, "WAN:\n", poolName("dc1", true, "", ""))
	require.Equal(t, "dc1 (LAN) [partition: part1]:\n", poolName("dc1", false, "part1", ""))
}
