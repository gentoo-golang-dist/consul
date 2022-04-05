//go:build consulent
// +build consulent

package create

import (
	"flag"
	"fmt"
	"io"

	"github.com/mitchellh/cli"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/acl"
	"github.com/hashicorp/consul/command/flags"
	"github.com/hashicorp/consul/command/namespace"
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

	name        string
	description string
	policyIDs   []string
	roleIDs     []string
	policyNames []string
	roleNames   []string
	nsMeta      map[string]string

	showMeta  bool
	format    string
	testStdin io.Reader
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)
	c.http = &flags.HTTPFlags{}
	c.flags.BoolVar(&c.showMeta, "show-meta", false, "Indicates that namespace metadata such "+
		"as the raft indices should be shown for the namespace")
	c.flags.StringVar(&c.format, "format", "pretty", "How to output the results. The choices are: "+
		"pretty or json")
	c.flags.StringVar(&c.name, "name", "", "The namespace's name. This flag is required.")
	c.flags.StringVar(&c.description, "description", "", "A description of the namespace.")
	c.flags.Var((*flags.AppendSliceValue)(&c.policyIDs), "default-policy-id", "ID of a policy from the "+
		"default namespace to inject for all tokens in this namespace. May be specified multiple times.")
	c.flags.Var((*flags.AppendSliceValue)(&c.policyNames), "default-policy-name", "Name of a policy from the "+
		"default namespace to inject for all tokens in this namespace. May be specified multiple times.")
	c.flags.Var((*flags.AppendSliceValue)(&c.roleIDs), "default-role-id", "ID of a role from the "+
		"default namespace to inject for all tokens in this namespace. May be specified multiple times.")
	c.flags.Var((*flags.AppendSliceValue)(&c.roleNames), "default-role-name", "Name of a role from the "+
		"default namespace to inject for all tokens in this namespace. May be specified multiple times.")
	c.flags.Var((*flags.FlagMapValue)(&c.nsMeta), "meta", "Metadata to set on the namespace, formatted as "+
		"key=value. This flag may be specified multiple times to set multiple meta fields")

	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	c.http.AddPartitionFlag(c.flags)

	c.help = flags.Usage(help, c.flags)
}

func (c *cmd) Run(args []string) int {
	if err := c.flags.Parse(args); err != nil {
		return 1
	}

	if len(c.flags.Args()) > 0 {
		c.UI.Error("Too many arguments provided, expected 0")
		return 1
	}

	if c.name == "" {
		c.UI.Error("The -name option is required for specifying the namespace name to create")
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connect to Consul agent: %s", err))
		return 1
	}

	// create the basic namespace
	ns := api.Namespace{
		Name:        c.name,
		Description: c.description,
		Meta:        c.nsMeta,
	}

	if len(c.policyIDs) > 0 || len(c.policyNames) > 0 || len(c.roleIDs) > 0 || len(c.roleNames) > 0 {
		ns.ACLs = &api.NamespaceACLConfig{}

		for _, policyName := range c.policyNames {
			// We could resolve names to IDs here but there isn't any reason why it would be
			// better than allowing the agent to do it.
			ns.ACLs.PolicyDefaults = append(ns.ACLs.PolicyDefaults, api.ACLLink{Name: policyName})
		}

		for _, roleName := range c.roleNames {
			// We could resolve names to IDs here but there isn't any reason why it would be
			// better than allowing the agent to do it.
			ns.ACLs.RoleDefaults = append(ns.ACLs.RoleDefaults, api.ACLLink{Name: roleName})
		}

		// resolve partial policy ids
		for _, policyID := range c.policyIDs {
			policyID, err := acl.GetPolicyIDFromPartial(client, policyID)
			if err != nil {
				c.UI.Error(fmt.Sprintf("Error resolving policy ID %s: %v", policyID, err))
				return 1
			}
			ns.ACLs.PolicyDefaults = append(ns.ACLs.PolicyDefaults, api.ACLLink{ID: policyID})
		}

		// resolve partial role ids
		for _, roleID := range c.roleIDs {
			roleID, err := acl.GetRoleIDFromPartial(client, roleID)
			if err != nil {
				c.UI.Error(fmt.Sprintf("Error resolving role ID %s: %v", roleID, err))
				return 1
			}
			ns.ACLs.RoleDefaults = append(ns.ACLs.RoleDefaults, api.ACLLink{ID: roleID})
		}
	}

	namespaces := client.Namespaces()

	nsOut, _, err := namespaces.Create(&ns, nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error creating namespace %q : %v", ns.Name, err))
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
		c.UI.Warn(fmt.Sprintf("No namespace returned by the create request for namespace %q", ns.Name))
	}

	return 0
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(c.help, nil)
}

const (
	synopsis = "Create a Namespace"
	help     = `
Usage: consul namespace create -name <namespace name> [options]

  Request a namespace to be created. Construction of the namespace
  definition is handled by this command from the CLI arguments.

  Example:

    $ consul namespace create -name ns1 -description "first namespace"
`
)
