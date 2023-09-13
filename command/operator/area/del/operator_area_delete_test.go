//go:build consulent
// +build consulent

package del

import (
	"strings"
	"testing"

	"github.com/mitchellh/cli"
)

func TestOperatorAreaDeleteCommand_noTabs(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New(cli.NewMockUi()).Help(), '\t') {
		t.Fatal("help has tabs")
	}
}
