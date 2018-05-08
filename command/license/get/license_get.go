package get

import (
   "flag"
   "fmt"
   "time"

   "github.com/hashicorp/consul/agent/license"
   "github.com/hashicorp/consul/command/flags"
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

   client, err := c.http.APIClient()
   if err != nil {
      c.UI.Error(fmt.Sprintf("Error initializing client: %v", err))
      return 1
   }

   operator := client.Operator()
   
   resp, err := operator.LicenseGet(nil)
   if err != nil {
      c.UI.Error(fmt.Sprintf("Error getting license: %v", err))
      return 1
   }
   
   if resp.Valid {
      c.UI.Output("License is valid")
      c.OutputLicenseInfo(resp.License, false)
      return 0
   } else if resp.License != nil {
      now := time.Now()
      if resp.License.ExpirationTime.Before(now) {
         c.UI.Output("License has expired!")
         c.OutputLicenseInfo(resp.License, true)
      } else {
         c.UI.Output("License is invalid!")
         for _, warn := range resp.Warnings {
            c.UI.Output(fmt.Sprintf("   %s", warn))
         }
         c.OutputLicenseInfo(resp.License, false)
      }
      return 1
   } else {
      c.UI.Output("Consul is unlicensed")
      return 0
   }
}

func (c *cmd) OutputLicenseInfo(lic *license.License, expired bool) {
   if expired {
      c.UI.Output(fmt.Sprintf("Expired At: %s", lic.ExpirationTime.String()))
   } else {
      c.UI.Output(fmt.Sprintf("Expires At: %s", lic.ExpirationTime.String()))
   }
   c.UI.Output(fmt.Sprintf("Datacenter: %s", lic.InstallationID))
   if pkg, ok := lic.Flags["package"].(string); ok {
      c.UI.Output(fmt.Sprintf("Package: %s", pkg))
   }
   features := ""
   first := true
   for _, f := range lic.Features().List() {
      if !first {
         features += ", "
      } else {
         first = false
      }
      features += f.String()
   }
   c.UI.Output(fmt.Sprintf("Licensed Features: %s", features))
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
