//go:build consulent
// +build consulent

package members

import (
	"strconv"
	"strings"
	"testing"

	"github.com/mitchellh/cli"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/sdk/freeport"
)

func TestSegment_Members(t *testing.T) {
	t.Parallel()

	ports := freeport.MustTake(2)
	defer freeport.Return(ports)

	hclConfig := `
	bind_addr = "127.0.0.1"
	advertise_addr = "127.0.0.1"
	datacenter = "dc1"
	bootstrap = true
	server = true
	performance {
		raft_multiplier = 1
	}
	segments = [
		{
			name = "alpha"
			bind = "127.0.0.1"
			advertise = "127.0.0.1"
			port = ` + strconv.Itoa(ports[0]) + `
		},
		{
			name = "beta"
			bind = "127.0.0.1"
			advertise ="127.0.0.1"
			port = ` + strconv.Itoa(ports[1]) + `
		}
	]`
	a1 := agent.NewTestAgent(t, hclConfig)
	defer a1.Shutdown()

	// Not specifying a segment
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}

		// Node name
		if !strings.Contains(ui.OutputWriter.String(), a1.Config.NodeName) {
			t.Fatalf("bad: %#v", ui.OutputWriter.String())
		}

		// Segment
		if !strings.Contains(ui.OutputWriter.String(), "<all>") {
			t.Fatalf("bad: %#v", ui.OutputWriter.String())
		}
	}

	// Specify a segment that exists
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-segment=alpha",
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}

		// Node name
		if !strings.Contains(ui.OutputWriter.String(), a1.Config.NodeName) {
			t.Fatalf("bad: %#v", ui.OutputWriter.String())
		}

		// Segment
		if !strings.Contains(ui.OutputWriter.String(), "alpha") {
			t.Fatalf("bad: %#v", ui.OutputWriter.String())
		}
	}

	// Segment that doesn't exist
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-status=a.*e",
			"-segment=nope",
		}

		code := c.Run(args)
		if code != 1 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
	}

	// Start a second agent joining as a client on a segment
	clientHclConfig := `
		bind_addr = "127.0.0.1"
		advertise_addr = "127.0.0.1"
		datacenter = "dc1"
		server = false
		bootstrap = false
		segment = "alpha"`
	a2 := agent.NewTestAgent(t, clientHclConfig)
	defer a2.Shutdown()

	_, err := a2.JoinLAN([]string{a1.SegmentAddr("alpha")}, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Should see the client agent when passing the segment
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-status=a.*e",
			"-segment=alpha",
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}

		// Node name
		if !strings.Contains(ui.OutputWriter.String(), a2.Config.NodeName) {
			t.Fatalf("bad: %#v", ui.OutputWriter.String())
		}

		// Segment
		if !strings.Contains(ui.OutputWriter.String(), "alpha") {
			t.Fatalf("bad: %#v", ui.OutputWriter.String())
		}
	}

	// Should not see the client agent when passing different segment
	{
		ui := cli.NewMockUi()
		c := New(ui)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-status=a.*e",
			"-segment=beta",
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}

		// Should not contain client node name
		if strings.Contains(ui.OutputWriter.String(), a2.Config.NodeName) {
			t.Fatalf("bad: %#v", ui.OutputWriter.String())
		}

		// Segment
		if !strings.Contains(ui.OutputWriter.String(), "beta") {
			t.Fatalf("bad: %#v", ui.OutputWriter.String())
		}
	}
}
