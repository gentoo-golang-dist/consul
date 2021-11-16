//go:build consulent
// +build consulent

package create

import (
	"strings"
	"testing"

	"github.com/mitchellh/cli"
)

func TestOperatorAreaCreateCommand_noTabs(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New(cli.NewMockUi()).Help(), '\t') {
		t.Fatal("help has tabs")
	}
}
