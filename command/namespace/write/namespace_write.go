// +build consulent

package write

import (
	"flag"
	"fmt"
	"io"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/command/helpers"
	"github.com/hashicorp/consul/command/namespace"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/hcl"
	"github.com/mitchellh/cli"
	"github.com/mitchellh/mapstructure"
)

func New(ui cli.Ui) *cmd {
	c := &cmd{UI: ui}
	c.init()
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

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.http = &flags.HTTPFlags{}
	c.flags.BoolVar(&c.showMeta, "meta", false, "Indicates that namespace metadata such "+
		"as the raft indices should be shown for the namespace")
	c.flags.StringVar(&c.format, "format", "pretty", "How to output the results. The choices are: "+
		"pretty or json")
	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	c.help = flags.Usage(help, c.flags)
}

func (c *cmd) Run(args []string) int {
	if err := c.flags.Parse(args); err != nil {
		return 1
	}

	args = c.flags.Args()
	if len(args) != 1 {
		c.UI.Error("Must provide exactly one positional argument to specify the namespace to write")
		return 1
	}

	data, err := helpers.LoadDataSourceNoRaw(args[0], c.testStdin)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Failed to load data: %v", err))
		return 1
	}

	ns, err := decodeNamespace(string(data))
	if err != nil {
		c.UI.Error(fmt.Sprintf("Failed to parse namespace input: %v", err))
		return 1
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connect to Consul agent: %s", err))
		return 1
	}

	namespaces := client.Namespaces()

	nsOut, _, err := namespaces.Update(ns, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error writing namespace %q : %v", ns.Name, err))
		return 1
	}

	if nsOut != nil {
		switch c.format {
		case "json":
			return namespace.PrintJSON(nsOut, c.UI)
		default:
			namespace.Print(nsOut, c.UI, c.showMeta)
		}
	} else {
		c.UI.Warn(fmt.Sprintf("No namespace returned by the write request for namespace %q", ns.Name))
	}

	return 0
}

func decodeNamespace(data string) (*api.Namespace, error) {
	var raw map[string]interface{}
	err := hcl.Decode(&raw, data)
	if err != nil {
		return nil, err
	}

	raw = lib.PatchSliceOfMaps(raw, []string{
		"acls.policy_defaults",
		"acls.PolicyDefaults",
		"ACLs.policy_defaults",
		"ACLs.PolicyDefaults",
		"acls.role_defaults",
		"acls.RoleDefaults",
		"ACLs.role_defaults",
		"ACLs.RoleDefaults"}, nil)

	lib.TranslateKeys(raw, map[string]string{
		"deleted_at":      "DeletedAt",
		"policy_defaults": "PolicyDefaults",
		"role_defaults":   "RoleDefaults",
	})

	var ns api.Namespace
	err = mapstructure.Decode(raw, &ns)
	return &ns, err
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(c.help, nil)
}

const synopsis = "Create or update a Namespace from its full definition"
const help = `
Usage: consul namespace write [options] <namespace definition>

  Request a namespace to be created or updated. The namespace definition
  argument is either a file path or '-' to indicate that the namespace
  should be read from stdin. The data should be either in HCL or
  JSON form.

  Example (from file):

    $ consul namespace write ns1.hcl

  Example (from stdin):

    $ consul config write -
`
