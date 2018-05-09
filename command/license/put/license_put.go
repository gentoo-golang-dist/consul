package get

import (
   "flag"
   "fmt"
   "io"

   "github.com/hashicorp/consul/command/flags"
   "github.com/hashicorp/consul/command/helpers"
   "github.com/hashicorp/consul/command/license"
   "github.com/mitchellh/cli"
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
   
   // testStdin is the input for testing.
   testStdin io.Reader
}

func (c *cmd) init() {
   c.flags = flag.NewFlagSet("", flag.ContinueOnError)
   c.http = &flags.HTTPFlags{}
   flags.Merge(c.flags, c.http.ClientFlags())
   flags.Merge(c.flags, c.http.ServerFlags())
   c.help = flags.Usage(help, c.flags)
}

func (c *cmd) Run(args []string) int {
   if err := c.flags.Parse(args); err != nil {
      if err == flag.ErrHelp {
         return 0
      }
      c.UI.Error(fmt.Sprintf("Failed to parse args: %v", err))
      return 1
   }
   
   // Check for arg validation
   args = c.flags.Args()
   data, err := c.dataFromArgs(args)
   if err != nil {
      c.UI.Error(fmt.Sprintf("Error! %s", err))
      return 1
   }

   client, err := c.http.APIClient()
   if err != nil {
      c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
      return 1
   }
  
   resp, err := client.Operator().LicensePut(data, nil)
   if err != nil {
      c.UI.Error(fmt.Sprintf("Error putting license: %v", err))
      return 1
   }
   
   return license.OutputLicenseReply(c.UI, resp)
}

func (c *cmd) dataFromArgs(args []string) (string, error) {
   switch len(args) {
   case 0:
      return "", fmt.Errorf("Missing LICENSE argument")
   case 1:
      return helpers.LoadDataSource(args[0], c.testStdin)
   default:
      return "", fmt.Errorf("Too many arguments (expected 1, got %d)", len(args))
   }
}

func (c *cmd) Synopsis() string {
   return synopsis
}

func (c *cmd) Help() string {
   return flags.Usage(help, c.flags)
}

const synopsis = "Puts a new license in the datacenter"
const help = `
Usage: consul license put [options] LICENSE

Puts a new license in the datacenter

  Put a new license from a file:

      $ consul license put @consul.license

  Install a new license from stdin:

      $ consul license put -

  Install a new license from a string:

      $ consul license put "<license blob>"
`
