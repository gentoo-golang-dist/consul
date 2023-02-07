//go:build consulent
// +build consulent

package members

import (
	"strings"
	"testing"

	"github.com/mitchellh/cli"
)

func TestOperatorAreaMembersCommand_noTabs(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New(cli.NewMockUi()).Help(), '\t') {
		t.Fatal("help has tabs")
	}
}
