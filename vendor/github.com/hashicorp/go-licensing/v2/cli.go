package licensing

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/ioutil"
	"os"
	"time"

	multierror "github.com/hashicorp/go-multierror"
	"github.com/mitchellh/cli"
)

const (
	inspectLicenseCommandHelp  = "inspect a signed license"
	inspectLicenseCommandUsage = "license inspect"
)

// the uiWriter is a small utility to allow for
type uiWriter func(string)

func (w uiWriter) Write(b []byte) (n int, err error) {
	w(string(b))
	return len(b), nil
}

// FlagOutput is the callback that products can provide to
// add custom output for the product specific Flags
type FlagOutput func(cli.Ui, *License) error

type inspectCommandOption func(*inspectLicenseCommand)

// WithFlagOutput is used to define a function to output product
// specific information contained within the opaque flags mapping
func WithFlagOutput(output FlagOutput) inspectCommandOption {
	return func(c *inspectLicenseCommand) {
		c.flagOutput = output
	}
}

// WithExtraValidation is used to provide a function that the validator
// will be configured to use for validating the opaque flags mapping.
func WithExtraValidation(validate ValidationFunc) inspectCommandOption {
	return func(c *inspectLicenseCommand) {
		c.extraValidation = validate
	}
}

// WithEnvVars is used to tell the CLI the names of the environment
// variables that can be used to load the license.
func WithEnvVars(blob string, path string) inspectCommandOption {
	return func(c *inspectLicenseCommand) {
		c.blobVar = blob
		c.pathVar = path
	}
}

// WithProductName is used to "burn in" the product name that
// we validate the licenses against. If not used then a CLI
// flag will be generated to take the product name as an option.
func WithProductName(name string) inspectCommandOption {
	return func(c *inspectLicenseCommand) {
		c.productName = name
	}
}

// WithCommandName provides a the string name to use when outputting
// help information. This will be inserted into the string:
//
// Usage: <command name> [<license file>]
func WithCommandName(commandName string) inspectCommandOption {
	return func(c *inspectLicenseCommand) {
		c.commandName = commandName
	}
}

// WithExamples is used to provide example command invocations for
// adding into the help output between the main usage line and
// the option listing.
func WithExamples(examples string) inspectCommandOption {
	return func(c *inspectLicenseCommand) {
		c.examples = examples
	}
}

// WithExtraPubKeys adds extra public keys to be allowed for
// validation purposes
func WithExtraPubKeys(keys []string) inspectCommandOption {
	return func(c *inspectLicenseCommand) {
		c.extraPubKeys = keys
	}
}

// WithHiddenTermination enables suppression of outputting
// information about the termination time if the particular
// product decides that this information should not be exposed
// to the user.
func WithHiddenTermination(hide bool) inspectCommandOption {
	return func(c *inspectLicenseCommand) {
		c.hideTerminationTime = hide
	}
}

// InspectLicenseCommandFactory is used to generate the command factory that
// produces the license inspection command. Basically we just need to close
// on the options and the ui parameter so that we can provide a factory
// that implements the mitchellh/cli.Factory interface.
func InspectLicenseCommandFactory(ui cli.Ui, options ...inspectCommandOption) cli.CommandFactory {
	if ui == nil {
		ui = &cli.BasicUi{Writer: os.Stdout, ErrorWriter: os.Stderr}
	}
	return func() (cli.Command, error) {
		return newInspectLicenseCommand(ui, options)
	}
}

type inspectLicenseCommand struct {
	fs                  *flag.FlagSet
	ui                  cli.Ui
	extraValidation     ValidationFunc
	flagOutput          FlagOutput
	blobVar             string
	pathVar             string
	productName         string
	installationID      string
	commandName         string
	examples            string
	extraPubKeys        []string
	hideTerminationTime bool
}

func newInspectLicenseCommand(ui cli.Ui, options []inspectCommandOption) (*inspectLicenseCommand, error) {
	c := &inspectLicenseCommand{ui: ui}

	// this applies all of the configured options
	for _, opt := range options {
		opt(c)
	}

	c.fs = flag.NewFlagSet(inspectLicenseCommandUsage, flag.ContinueOnError)
	// only present this as an option if the command was not configured with a builtin product name
	if c.productName == "" {
		c.fs.StringVar(&c.productName, "product", "", "Name of the product to validate the license against")
	}
	c.fs.StringVar(&c.installationID, "installation-id", "", "Installation ID to validate the license against")
	c.fs.Usage = func() {
		c.ui.Error(c.Help())
	}

	return c, nil
}

// Help will generate the help text for this CLI command. If a UsageFunc
// was provided during command creation then this will simply call it.
func (c *inspectLicenseCommand) Help() string {
	var buf bytes.Buffer
	usage := c.commandName
	if c.commandName == "" {
		usage = inspectLicenseCommandUsage
	}

	c.fs.SetOutput(&buf)
	buf.WriteString(fmt.Sprintf("Usage: %s [<options>] [<license file>]\n\n", usage))
	if c.examples != "" {
		buf.WriteString(c.examples)
	}
	buf.WriteString("Options:\n\n")
	c.fs.PrintDefaults()
	c.fs.SetOutput(uiWriter(c.ui.Error))

	return buf.String()
}

// Synopsis returns some generic help text useful when showing subcommand listings
func (c *inspectLicenseCommand) Synopsis() string {
	return inspectLicenseCommandHelp
}

// Run actually executes the license inspect CLI utility. This will require
// that either the license file is specified as a positional argument or that
// a license can be loaded from the environment.
func (c *inspectLicenseCommand) Run(args []string) int {
	// set the output destination for flag parsing errors to
	// use the ui's Error func.
	c.fs.SetOutput(uiWriter(c.ui.Error))
	err := c.fs.Parse(args)
	if err == flag.ErrHelp {
		return 0
	} else if err != nil {
		return 1
	}

	var path string
	if len(args) == 1 {
		path = args[0]
	}

	license, err := c.loadLicense(path)
	if err != nil {
		c.ui.Error(err.Error())
		return 1
	}

	v, err := NewValidator(c.extraPubKeys, c.productName, c.installationID, c.extraValidation)
	if err != nil {
		c.ui.Error(fmt.Sprintf("Error creating the license validator: %v", err))
		return 1
	}

	lic, err := v.Validate(license)
	// Note that the Validate func will return a non-nil license if
	// the signature was valid and the license structure could be parsed.
	// even if there are validity errors for things like product name
	// mismatches or an already terminated license.
	if lic != nil {
		c.ui.Output(fmt.Sprintf("Product: %s", lic.Product))
		c.ui.Output(fmt.Sprintf("License ID: %s", lic.LicenseID))
		c.ui.Output(fmt.Sprintf("Customer ID: %s", lic.CustomerID))
		c.ui.Output(fmt.Sprintf("Installation ID: %s", lic.InstallationID))
		c.ui.Output(fmt.Sprintf("Issue Time: %s", lic.IssueTime.String()))
		c.ui.Output(fmt.Sprintf("Start Time: %s", lic.StartTime.String()))
		c.ui.Output(fmt.Sprintf("Expiration Time: %s", lic.ExpirationTime.String()))
		if !c.hideTerminationTime {
			c.ui.Output(fmt.Sprintf("Termination Time: %s", lic.TerminationTime.String()))
		}
		if c.flagOutput != nil {
			c.flagOutput(c.ui, lic)
		} else if len(lic.Flags) > 0 {
			data, err := json.MarshalIndent(lic.Flags, "", "   ")
			if err != nil {
				c.ui.Error("Flags: error decoding license flags")
			} else {
				c.ui.Output(fmt.Sprintf("Flags: %s", data))
			}

		}

		// normally the validation will not error if the license is expired but
		// not terminated as for most purposes this should just cause a bunch
		// of warnings. For our purposes here, we do want to notify the user of this.
		now := time.Now()
		if lic.ExpirationTime.Before(now) && !lic.TerminationTime.Before(now) {
			err = multierror.Append(err, fmt.Errorf("license is expired"))
		}
	}

	if err != nil {
		if merr, ok := err.(*multierror.Error); ok {
			merr.ErrorFormat = func(errors []error) string {
				var buf bytes.Buffer
				for _, err := range errors {
					buf.WriteString(fmt.Sprintf("   * %v\n", err))
				}
				return buf.String()
			}
		}

		c.ui.Error(fmt.Sprintf("Validation Errors:\n%v", err))
		return 1
	} else {
		// extra new line to make the output look nicer
		c.ui.Output("\nLicense is valid")
	}

	return 0
}

// loadLicense will load the license from the env or the path parameter.
// The precedence is:
//    1. path parameter
//    2. license env var
//    3. license path env var
//
// This helper function will also output to the ui what the source
// of the license is.
func (c *inspectLicenseCommand) loadLicense(path string) (string, error) {
	// override the license path using the env var
	if path == "" {
		if c.blobVar != "" {
			// attempt to load the license from the env var holding a signed license
			if license := os.Getenv(c.blobVar); license != "" {
				c.ui.Output(fmt.Sprintf("Source: %s environment variable", c.blobVar))
				return license, nil
			}
		}

		if c.pathVar != "" {
			if licensePath := os.Getenv(c.pathVar); licensePath != "" {
				path = licensePath
				c.ui.Output(fmt.Sprintf("Source: %s (path from the %s environment variable)", path, c.pathVar))
			}
		}
	} else {
		c.ui.Output(fmt.Sprintf("Source: %s", path))
	}

	// read the license from the path
	if path != "" {
		license, err := ioutil.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("error reading from license file %q: %w", path, err)
		}
		return string(license), nil
	}

	return "", fmt.Errorf("No license file specified and one could not be located in the environment")
}
