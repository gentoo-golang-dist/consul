//go:build consulent
// +build consulent

package write

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/hashicorp/consul/command/partition"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/command/helpers"
	"github.com/hashicorp/consul/lib/decode"
	"github.com/hashicorp/hcl"
	"github.com/mitchellh/cli"
	"github.com/mitchellh/mapstructure"
)

func New(ui cli.Ui) *cmd {
	c := &cmd{UI: ui}
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.http = &flags.HTTPFlags{}
	c.flags.BoolVar(&c.showMeta, "show-meta", false, "Indicates that admin partition metadata such "+
		"as the raft indices should be shown for the admin partition")
	c.flags.StringVar(&c.format, "format", "pretty", "How to output the results. The choices are: "+
		"pretty or json")
	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	return c
}

type cmd struct {
	UI    cli.Ui
	flags *flag.FlagSet
	http  *flags.HTTPFlags
	help  string

	showMeta  bool
	format    string
	testStdin io.Reader
}

func (c *cmd) Run(args []string) int {
	if err := c.flags.Parse(args); err != nil {
		return 1
	}

	args = c.flags.Args()
	if len(args) != 1 {
		c.UI.Error("Must provide exactly one positional argument to specify the admin partition to write")
		return 1
	}

	data, err := helpers.LoadDataSourceNoRaw(args[0], c.testStdin)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Failed to load data: %v", err))
		return 1
	}

	p, err := decodePartition(data)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Failed to parse admin partition input: %v", err))
		return 1
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connect to Consul agent: %s", err))
		return 1
	}

	partitions := client.Partitions()

	pOut, _, err := partitions.Update(context.Background(), p, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error writing admin partition %q : %v", p.Name, err))
		return 1
	}

	if pOut != nil {
		switch c.format {
		case "json":
			return partition.PrintJSON(pOut, c.UI)
		default:
			partition.Print(pOut, c.UI, c.showMeta)
		}
	} else {
		c.UI.Warn(fmt.Sprintf("No admin partition returned by the write request for admin partition %q", p.Name))
	}

	return 0
}

func decodePartition(data string) (*api.AdminPartition, error) {
	var raw map[string]interface{}
	err := hcl.Decode(&raw, data)
	if err != nil {
		return nil, err
	}

	var p api.AdminPartition
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			decode.HookWeakDecodeFromSlice,
			decode.HookTranslateKeys,
		),
		Result: &p,
	})
	if err != nil {
		return nil, err
	}
	err = decoder.Decode(raw)
	return &p, err
}

func (c *cmd) Synopsis() string {
	return "Create or update an Admin Partition from its full definition"
}

func (c *cmd) Help() string {
	return flags.Usage(help, c.flags)
}

const (
	help = `
Usage: consul admin-partition write [options] <admin partition definition>

  Request an admin partition to be created or updated. The admin partition definition
  argument is either a file path or '-' to indicate that the admin partition
  should be read from stdin. The data should be either in HCL or
  JSON form.

  Example (from file):

    $ consul admin-partition write my-partition.hcl

  Example (from stdin):

    $ consul admin-partition write -
`
)
