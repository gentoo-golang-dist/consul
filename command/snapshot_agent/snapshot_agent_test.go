package snapshot_agent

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

func TestSnapshotAgentCommand_implements(t *testing.T) {
	var _ cli.Command = &SnapshotAgentCommand{}
}

func TestSnapshotAgentCommand_Validation(t *testing.T) {
	ui := new(cli.MockUi)
	c := &SnapshotAgentCommand{Ui: ui}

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

func TestSnapshotAgentCommand_Run(t *testing.T) {
	srv := testutil.NewTestServer(t)
	defer srv.Stop()

	ui := new(cli.MockUi)
	c := &SnapshotAgentCommand{Ui: ui}

	dir, err := ioutil.TempDir("", "snapshot")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer os.RemoveAll(dir)

	args := []string{
		"-http-addr=" + srv.HTTPAddr,
		"-snapshot-path=" + dir,
		"-interval=0",
	}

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
