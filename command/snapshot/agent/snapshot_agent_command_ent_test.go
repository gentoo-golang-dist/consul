//go:build consulent

package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil"
)

func TestSnapshotAgentCommand_NoTabsInHelp(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New(cli.NewMockUi(), "", nil).Help(), '\t') {
		t.Fatal("help has tabs")
	}
}

func TestSnapshotAgentCommand_Validation(t *testing.T) {
	dir, err := os.MkdirTemp("", "snapshot")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	scratchDir := filepath.Join(dir, "scratch")
	localDir := filepath.Join(dir, "local")

	cases := map[string]struct {
		args           []string
		expectedOutput string
	}{
		"s3 bucket not set": {
			[]string{"-aws-s3-region=nope"},
			"S3 requires",
		},
		"s3 region not set": {
			[]string{"-aws-s3-bucket=nope"},
			"S3 requires",
		},
		"local librarian with scratch configured": {
			[]string{"-local-scratch-path", scratchDir, "-local-path", localDir},
			"Local scratch path cannot be configured when using the local librarian",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ui := cli.NewMockUi()
			c := New(ui, "", nil)

			code := c.Run(tc.args)
			require.NotEqual(t, 0, code, "expected non-zero exit")

			actual := ui.ErrorWriter.String()
			require.Containsf(t, actual, tc.expectedOutput, "expected output to contain %q, got: %q", tc.expectedOutput, actual)
		})
	}
}

func run(t *testing.T, args []string) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	srv, err := testutil.NewTestServerConfigT(t, nil)
	require.NoError(t, err)
	defer srv.Stop()
	srv.WaitForLeader(t)

	ui := cli.NewMockUi()
	c := New(ui, "", nil)

	dir, err := os.MkdirTemp("", "snapshot")
	require.NoError(t, err)
	defer os.RemoveAll(dir)

	args = append(args, "-http-addr="+srv.HTTPAddr)
	args = append(args, "-local-path="+dir)
	code := c.Run(args)
	require.Equalf(t, 0, code, "expected zero exit, got: %d, %s", code, ui.ErrorWriter.String())

	d, err := os.Open(dir)
	require.NoError(t, err)
	defer d.Close()

	names, err := d.Readdirnames(-1)
	require.NoError(t, err)
	require.Len(t, names, 1)
	file := names[0]

	f, err := os.Open(filepath.Join(dir, file))
	require.NoError(t, err)
	defer f.Close()

	client, err := api.NewClient(&api.Config{Address: srv.HTTPAddr})
	require.NoError(t, err)

	require.NoError(t, client.Snapshot().Restore(nil, f))
}

func TestSnapshotAgentCommand_Run(t *testing.T) {
	t.Run("one shot and exit by cli interval=0", func(t *testing.T) {
		run(t, []string{
			"-interval=0",
		})
	})

	t.Run("one-shot and exit by config file", func(t *testing.T) {
		run(t, []string{
			"-config-file=../../../test/snapshot_agent/one_shot.json",
		})
	})

	t.Run("one-shot and exit by directory with config file", func(t *testing.T) {
		run(t, []string{
			"-config-dir=../../../test/snapshot_agent",
		})
	})
}
