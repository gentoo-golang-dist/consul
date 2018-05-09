package get

import (
   "flag"
   "fmt"

   "github.com/hashicorp/consul/command/flags"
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
   signed bool
   help  string
}

func (c *cmd) init() {
   c.flags = flag.NewFlagSet("", flag.ContinueOnError)
   c.http = &flags.HTTPFlags{}
   c.flags.BoolVar(&c.signed, "signed", false, "Gets the signed license blob instead of a parsed license")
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

   client, err := c.http.APIClient()
   if err != nil {
      c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
      return 1
   }

   operator := client.Operator()
   
   if c.signed {
      resp, err := operator.LicenseGetSigned(nil)
      if err != nil {
         c.UI.Error(fmt.Sprintf("Error getting signed license: %v", err))
         return 1
      }   
      
      c.UI.Output(resp)
      return 0
   }
   
   resp, err := operator.LicenseGet(nil)
   if err != nil {
      c.UI.Error(fmt.Sprintf("Error getting license: %v", err))
      return 1
   }
   
   return license.OutputLicenseReply(c.UI, resp)
}


func (c *cmd) Synopsis() string {
   return synopsis
}

func (c *cmd) Help() string {
   return flags.Usage(help, c.flags)
}

const synopsis = "Get the current license"
const help = `
Usage: consul license get [options]

Get the current license.
`
