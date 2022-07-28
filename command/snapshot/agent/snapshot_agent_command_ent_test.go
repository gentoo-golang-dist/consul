//go:build consulent
// +build consulent

package agent

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/mitchellh/cli"
)

func TestSnapshotAgentCommand_noTabs(t *testing.T) {
	t.Parallel()
	if strings.ContainsRune(New(cli.NewMockUi(), "", nil).Help(), '\t') {
		t.Fatal("help has tabs")
	}
}

func TestSnapshotAgentCommand_Validation(t *testing.T) {
	dir, err := ioutil.TempDir("", "snapshot")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer os.RemoveAll(dir)

	scratchDir := filepath.Join(dir, "scratch")
	localDir := filepath.Join(dir, "local")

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
		"local librarian with scratch configured": {
			[]string{"-local-scratch-path", scratchDir, "-local-path", localDir},
			"Local scratch path cannot be configured when using the local librarian",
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

	dir, err := ioutil.TempDir("", "snapshot")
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

func TestSnapshotAgentCommand_Run(t *testing.T) {
	run(t, []string{
		"-interval=0",
	})

	run(t, []string{
		"-config-file=../../../test/snapshot_agent/one_shot.json",
	})

	run(t, []string{
		"-config-dir=../../../test/snapshot_agent",
	})
}
