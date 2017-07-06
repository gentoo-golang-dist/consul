package command

import (
	"net"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/mitchellh/cli"
)

func TestOperator_Area_Implements(t *testing.T) {
	var _ cli.Command = &OperatorAreaCommand{}
}

var validUUID = regexp.MustCompile(`[\da-f]{8}-[\da-f]{4}-[\da-f]{4}-[\da-f]{4}-[\da-f]{12}`)

func TestOperator_Area_CRUD(t *testing.T) {
	a1 := agent.NewTestAgent(t.Name(), nil)
	defer a1.Shutdown()

	// Create an area.
	var areaID string
	{
		ui := new(cli.MockUi)
		c := OperatorAreaCreateCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-peer-datacenter=dc2",
			"-retry-join=127.0.0.1",
			"-retry-join=127.0.0.2",
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
		output := strings.TrimSpace(ui.OutputWriter.String())
		areaID = validUUID.FindString(output)
		if areaID == "" {
			t.Fatalf("bad: %s", output)
		}
	}

	// Update the area.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaUpdateCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-peer-datacenter=dc2",
			"-use-tls=true",
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}

		areas, _, err := a1.Client().Operator().AreaGet(areaID, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(areas) != 1 {
			t.Fatalf("bad: %v", areas)
		}
		if !areas[0].UseTLS {
			t.Fatalf("bad: %v", areas[0])
		}
	}

	// List all areas.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaListCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
		output := strings.TrimSpace(ui.OutputWriter.String())
		if !strings.Contains(output, areaID) {
			t.Fatalf("bad: %s", output)
		}
		if !strings.Contains(output, "dc2") {
			t.Fatalf("bad: %s", output)
		}
		if !strings.Contains(output, "127.0.0.1,127.0.0.2") {
			t.Fatalf("bad: %s", output)
		}
	}

	// Get members for all areas.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaMembersCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
		output := strings.TrimSpace(ui.OutputWriter.String())
		if !strings.Contains(output, areaID) {
			t.Fatalf("bad: %s", output)
		}
	}

	// Get members by peer DC.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaMembersCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-peer-datacenter=dc2",
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
		output := strings.TrimSpace(ui.OutputWriter.String())
		if !strings.Contains(output, areaID) {
			t.Fatalf("bad: %s", output)
		}
	}

	// Get members by area ID.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaMembersCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-id=" + areaID,
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
		output := strings.TrimSpace(ui.OutputWriter.String())
		if !strings.Contains(output, areaID) {
			t.Fatalf("bad: %s", output)
		}
	}

	// Get the agent's own address so we have a good endpoint to join to.
	self, _, err := net.SplitHostPort(a1.HTTPAddr())
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Join by peer DC.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaJoinCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-peer-datacenter=dc2",
			self,
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
	}

	// Join peer by area ID.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaJoinCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-id=" + areaID,
			self,
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
	}

	// Delete by peer DC.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaDeleteCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-peer-datacenter=dc2",
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
	}

	// Create another area to delete by ID.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaCreateCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-peer-datacenter=dc3",
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
		output := strings.TrimSpace(ui.OutputWriter.String())
		areaID = validUUID.FindString(output)
		if areaID == "" {
			t.Fatalf("bad: %s", output)
		}
	}

	// Delete by area ID.
	{
		ui := new(cli.MockUi)
		c := OperatorAreaDeleteCommand{
			BaseCommand: BaseCommand{
				UI:    ui,
				Flags: FlagSetHTTP,
			},
		}
		args := []string{
			"-http-addr=" + a1.HTTPAddr(),
			"-id=" + areaID,
		}

		code := c.Run(args)
		if code != 0 {
			t.Fatalf("bad: %d. %#v", code, ui.ErrorWriter.String())
		}
		output := strings.TrimSpace(ui.OutputWriter.String())
		if !strings.Contains(output, areaID) {
			t.Fatalf("bad: %s", output)
		}
	}
}
