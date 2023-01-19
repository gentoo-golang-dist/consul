//go:build consulent
// +build consulent

package license

import (
	"fmt"
	"time"

	"github.com/mitchellh/cli"

	"github.com/hashicorp/consul/api"
)

func OutputLicenseReply(ui cli.Ui, resp *api.LicenseReply) int {
	if resp.Valid {
		ui.Output("License is valid")
		outputLicenseInfo(ui, resp.License, false)
		return 0
	} else if resp.License != nil {
		now := time.Now()
		if resp.License.ExpirationTime.Before(now) {
			ui.Output("License has expired!")
			outputLicenseInfo(ui, resp.License, true)
		} else {
			ui.Output("License is invalid!")
			for _, warn := range resp.Warnings {
				ui.Output(fmt.Sprintf("   %s", warn))
			}
			outputLicenseInfo(ui, resp.License, false)
		}
		return 1
	} else {
		// TODO - remove the expired message here in the future
		//        once the go-licensing library is updated post 1.1
		ui.Output("Consul is unlicensed or the license has expired")
		return 0
	}
}

func outputLicenseInfo(ui cli.Ui, lic *api.License, expired bool) {
	ui.Output(fmt.Sprintf("License ID: %s", lic.LicenseID))
	ui.Output(fmt.Sprintf("Customer ID: %s", lic.CustomerID))
	if expired {
		ui.Output(fmt.Sprintf("Expired At: %s", lic.ExpirationTime.String()))
	} else {
		ui.Output(fmt.Sprintf("Expires At: %s", lic.ExpirationTime.String()))
	}
	if !lic.IgnoreTermination {
		ui.Output(fmt.Sprintf("Terminates At: %s", lic.TerminationTime.String()))
	}
	ui.Output(fmt.Sprintf("Non-terminating: %t", lic.IgnoreTermination))
	ui.Output(fmt.Sprintf("Datacenter: %s", lic.InstallationID))
	if pkg, ok := lic.Flags["package"].(string); ok {
		ui.Output(fmt.Sprintf("Package: %s", pkg))
	}
	if len(lic.Modules) > 0 {
		ui.Output("Modules:")
		for _, mod := range lic.Modules {
			ui.Output(fmt.Sprintf("\t%v", mod))
		}
	}
	ui.Output("Licensed Features:")
	for _, f := range lic.Features {
		ui.Output(fmt.Sprintf("\t%s", f))
	}
}
