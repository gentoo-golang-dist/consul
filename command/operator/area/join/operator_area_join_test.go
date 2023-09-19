//go:build consulent
// +build consulent

package join

import (
	"strings"
	"testing"

	"github.com/mitchellh/cli"
)

func TestOperatorAreaJoinCommand_noTabs(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New(cli.NewMockUi()).Help(), '\t') {
		t.Fatal("help has tabs")
	}
}
