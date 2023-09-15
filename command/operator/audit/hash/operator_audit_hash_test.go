//go:build consulent
// +build consulent

package hash

import (
	"strings"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
)

const (
	auditConfig = `
		acl {
			enabled = true
			default_policy = "deny"
			tokens = { 
				agent = "53973d5a-8490-aeac-bdc8-751f7f8c4a7c"   
			}
		}
		audit { enabled = true }
	`
)

func TestOperatorAuditHashCommand_noTabs(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New(cli.NewMockUi()).Help(), '\t') {
		t.Fatal("help has tabs")
	}
}

func TestOperatorAuditHashCommand(t *testing.T) {
	t.Skip("TODO(flaky): investigate test")
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	t.Parallel()
	a := agent.NewTestAgent(t, auditConfig)
	defer a.Shutdown()

	ui := cli.NewMockUi()
	c := New(ui)
	args := []string{"-http-addr=" + a.HTTPAddr(), "-input=test"}

	// run with just input
	code := c.Run(args)

	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	// ensure it outputs an hmac
	output := strings.TrimSpace(ui.OutputWriter.String())
	if !strings.HasPrefix(output, "hmac_sha256:") {
		t.Fatalf("bad: %s", output)
	}

	// run with input and correct hash-to-match
	if ui.OutputWriter != nil {
		ui.OutputWriter.Reset()
	}
	hashToMatchArgs := append(args, "-hash-to-match="+output)

	code = c.Run(hashToMatchArgs)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}
	output = strings.TrimSpace(ui.OutputWriter.String())
	require.Equal(t, "Match", output)

	// run with input and wrong hash-to-match
	if ui.OutputWriter != nil {
		ui.OutputWriter.Reset()
	}
	hashToMatchArgs = append(args, "-hash-to-match=hmac_sha256:wrong")

	code = c.Run(hashToMatchArgs)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}
	output = strings.TrimSpace(ui.OutputWriter.String())
	require.Equal(t, "No match", output)

	// run with input and wrongly prefixed hmac
	if ui.OutputWriter != nil {
		ui.OutputWriter.Reset()
		ui.ErrorWriter.Reset()
	}
	hashToMatchArgs = append(args, "-hash-to-match=wrong")

	code = c.Run(hashToMatchArgs)
	if code == 0 {
		t.Fatalf("unexpected successful result: %#v", ui.OutputWriter.String())
	}
	require.Equal(t, 1, code)
	output = strings.TrimSpace(ui.ErrorWriter.String())
	require.Equal(t, "Must provide valid audit hmac hash. Prefix: `hmac_sha256:` must be included", output)
}
