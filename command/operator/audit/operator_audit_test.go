//go:build consulent
// +build consulent

package audit

import (
	"strings"
	"testing"
)

func TestOperatorAuditCommand_noTabs(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New().Help(), '\t') {
		t.Fatal("help has tabs")
	}
}
