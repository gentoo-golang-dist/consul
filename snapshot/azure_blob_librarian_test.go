//go:build consulent && !solaris
// +build consulent,!solaris

package snapshot

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBlobUrl(t *testing.T) {
	url := blobUrl("account", "suffix", "container", "file")
	expected := "https://account.blob.suffix/container/file"
	require.Equal(t, expected, url)
}
