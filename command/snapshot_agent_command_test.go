package command

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/testutil"
	"github.com/mitchellh/cli"
)

func testSnapshotAgentCommand(t *testing.T) (*cli.MockUi, *SnapshotAgentCommand) {
	ui := cli.NewMockUi()
	return ui, &SnapshotAgentCommand{
		BaseCommand: BaseCommand{
			UI:    ui,
			Flags: FlagSetHTTP,
		},
	}
}

func TestSnapshotAgentCommand_implements(t *testing.T) {
	var _ cli.Command = &SnapshotAgentCommand{}
}

func TestSnapshotAgentCommand_Validation(t *testing.T) {
	ui, c := testSnapshotAgentCommand(t)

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
		// Ensure our buffer is always clear
		if ui.ErrorWriter != nil {
			ui.ErrorWriter.Reset()
		}
		if ui.OutputWriter != nil {
			ui.OutputWriter.Reset()
		}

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
	srv, err := testutil.NewTestServer()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer srv.Stop()

	ui, c := testSnapshotAgentCommand(t)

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
		"-config-file=../../test/snapshot_agent/one_shot.json",
	})

	run(t, []string{
		"-config-dir=../../test/snapshot_agent",
	})
}
