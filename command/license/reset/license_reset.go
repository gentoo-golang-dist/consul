//go:build consulent
// +build consulent

package reset

import (
	"github.com/mitchellh/cli"
)

func New(ui cli.Ui) *cmd {
	c := &cmd{UI: ui}
	c.init()
	return c
}

type cmd struct {
	UI cli.Ui
}

func (c *cmd) init() {
}

func (c *cmd) Run(args []string) int {
	c.UI.Error("Consul 1.10 no longer supports API/CLI driven license management.")
	return 1
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return help
}

const synopsis = "Resets the license in the datacenter"
const help = `
Usage: consul license reset [options]

As of Consul Enterprise v1.10.0 this command will always error.
Please consult the following documentation regarding how to
now set the Consul Enterprise license:

https://www.consul.io/docs/upgrading/upgrade-specific#consul-1-10-0
`
