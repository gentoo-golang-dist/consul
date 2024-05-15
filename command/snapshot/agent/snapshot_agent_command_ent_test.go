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
	require.False(t, strings.ContainsRune(New(cli.NewMockUi(), "", nil).Help(), '\t'), "help has tabs")
}

func TestSnapshotAgentCommand_Validation(t *testing.T) {
	dir, err := os.MkdirTemp("", "snapshot")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer os.RemoveAll(dir)

	cases := map[string]struct {
		args   []string
		output string
	}{
		"incomplete s3 case 1": {
			[]string{"-aws-s3-region=nope"},
			"S3 requires",
		},
		"incomplete s3 case 2": {
			[]string{"-aws-s3-bucket=nope"},
			"S3 requires",
		},
	}

	for name, tc := range cases {
		ui := cli.NewMockUi()
		c := New(ui, "", nil)

		code := c.Run(tc.args)
		if code == 0 {
			t.Errorf("%s: expected non-zero exit", name)
		}

		output := ui.ErrorWriter.String()
		if !strings.Contains(output, tc.output) {
			t.Errorf("%s: expected %q to contain %q", name, output, tc.output)
		}
	}
}

func TestSnapshotAgentCommand_Run_Single_Destination(t *testing.T) {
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

func TestSnapshotAgentCommand_Run_Multiple_Destinations(t *testing.T) {
	// would be nice to use a tmpdir but the destinations are hardcoded in the config file
	t.Run("one shot with multiple destinations via config file", func(t *testing.T) {
		t.Cleanup(func() {
			os.RemoveAll("multi_dest1")
			os.RemoveAll("multi_dest2")
		})
		run_multi_dest(t,
			[]string{"-config-file=../../../test/snapshot_agent/multi_dest/multi_dest.json"},
			[]string{"multi_dest1", "multi_dest2"}, // these have to match the destinations in the config file
		)
	})
}

func run(t *testing.T, args []string) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	srv, err := testutil.NewTestServerConfigT(t, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer srv.Stop()
	srv.WaitForLeader(t)

	ui := cli.NewMockUi()
	c := New(ui, "", nil)

	dir, err := os.MkdirTemp("", "snapshot")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer os.RemoveAll(dir)

	args = append(args, "-http-addr="+srv.HTTPAddr)
	args = append(args, "-local-path="+dir)
	code := c.Run(args)
	if code != 0 {
		t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
	}

	d, err := os.Open(dir)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer d.Close()

	names, err := d.Readdirnames(-1)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(names) != 1 {
		t.Fatalf("bad: %v", names)
	}
	file := names[0]

	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer f.Close()

	client, err := api.NewClient(&api.Config{Address: srv.HTTPAddr})
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	if err := client.Snapshot().Restore(nil, f); err != nil {
		t.Fatalf("err: %v", err)
	}
}

func run_multi_dest(t *testing.T, args []string, destinations []string) {
	if testing.Short() {
		t.Skip("too slow for testing.Short")
	}
	srv, err := testutil.NewTestServerConfigT(t, nil)
	require.NoError(t, err)
	defer srv.Stop()
	srv.WaitForLeader(t)

	ui := cli.NewMockUi()
	c := New(ui, "", nil)

	args = append(args, "-http-addr="+srv.HTTPAddr)
	code := c.Run(args)
	require.Equalf(t, 0, code, "expected zero exit, got: %d, %s", code, ui.ErrorWriter.String())

	for _, dest := range destinations {
		// force deferred blocks to be executed per iteration
		func() {
			d, err := os.Open(dest)
			require.NoError(t, err)
			defer d.Close()

			names, err := d.Readdirnames(-1)
			require.NoError(t, err)
			require.Len(t, names, 1)
			file := names[0]

			client, err := api.NewClient(&api.Config{Address: srv.HTTPAddr})
			require.NoError(t, err)

			f, err := os.Open(filepath.Join(dest, file))
			require.NoError(t, err)
			defer f.Close()
			require.NoError(t, client.Snapshot().Restore(nil, f))
		}()
	}
}
