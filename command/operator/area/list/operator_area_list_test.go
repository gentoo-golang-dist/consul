//go:build consulent
// +build consulent

package list

import (
	"strings"
	"testing"

	"github.com/mitchellh/cli"
)

func TestOperatorAreaListCommand_noTabs(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New(cli.NewMockUi()).Help(), '\t') {
		t.Fatal("help has tabs")
	}
}
