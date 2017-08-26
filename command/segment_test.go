package command

import (
	"strings"
	"testing"

	"github.com/hashicorp/consul/agent"
)

func TestSegment_Members(t *testing.T) {
	t.Parallel()
	cfg := agent.TestConfig()
	cfg.Segments = []agent.NetworkSegment{
		{
			Name:      "alpha",
			Bind:      "127.0.0.1",
			Advertise: "127.0.0.1",
		},
		{
			Name:      "beta",
			Bind:      "127.0.0.1",
			Advertise: "127.0.0.1",
		},
	}
	a1 := agent.NewTestAgent(t.Name(), cfg)
	defer a1.Shutdown()

	// Not specifying a segment
	{
		ui, c := testMembersCommand(t)
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-status=a.*e",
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
		ui, c := testMembersCommand(t)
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
		ui, c := testMembersCommand(t)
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
	cfg2 := agent.TestConfig()
	cfg2.Segment = "alpha"
	cfg2.Server = false
	a2 := agent.NewTestAgent(t.Name(), cfg2)
	defer a2.Shutdown()

	_, err := a2.JoinLAN([]string{a1.SegmentAddr("alpha")})
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Should see the client agent when passing the segment
	{
		ui, c := testMembersCommand(t)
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
		ui, c := testMembersCommand(t)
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
