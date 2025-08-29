//go:build consulent

package inspect

import (
	"fmt"

	consullicense "github.com/hashicorp/consul-licensing/license"
	sharedlicensing "github.com/hashicorp/go-licensing/v3"
	"github.com/mitchellh/cli"

	"github.com/hashicorp/consul/agent/licensemanager"
)

func New(ui cli.Ui) (cli.Command, error) {
	return sharedlicensing.InspectLicenseCommandFactory(ui,
		sharedlicensing.WithEnvVars(licensemanager.LicenseEnvVar, licensemanager.LicensePathEnvVar),
		sharedlicensing.WithProductName(licensemanager.ProductName),
		sharedlicensing.WithExtraValidation(validate),
		sharedlicensing.WithFlagOutput(flagOutput),
		sharedlicensing.WithCommandName("consul license inspect"),
		sharedlicensing.WithExamples(exampleCommands),
	)()
}

func validate(lic *sharedlicensing.License) error {
	_, err := consullicense.NewLicense(lic)
	return err
}

func flagOutput(ui cli.Ui, lic *sharedlicensing.License) error {
	consulLicense, err := consullicense.NewLicense(lic)
	if err != nil {
		return err
	}

	if consulLicense.SKU != consullicense.SKUNone {
		ui.Output(fmt.Sprintf("Package: %v", consulLicense.SKU.String()))
	}

	if len(consulLicense.Modules) > 0 {
		ui.Output("Modules:")
		for _, mod := range consulLicense.Modules {
			ui.Output(fmt.Sprintf("\t%v", mod.DisplayString()))
		}
	}

	if consulLicense.Package != consullicense.PackageNone {
		ui.Output(fmt.Sprintf("Package: %v", consulLicense.Package.String()))
	}

	ui.Output("Features:")
	for _, feature := range consulLicense.Features.List() {
		ui.Output(fmt.Sprintf("\t%v", feature.String()))
	}

	return nil
}

var exampleCommands = fmt.Sprintf(`Inspect a license contained in a file:

    $ consul license inspect consul.hclic
	 
Inspect a license loaded from the environment:

    $ consul license inspect
	 
    This will look at the %s environment variable first
    and if not present then we will look for the file specified
    by the %s environment variable.

`, licensemanager.LicenseEnvVar, licensemanager.LicensePathEnvVar)
