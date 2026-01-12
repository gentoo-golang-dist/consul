package importedservices

// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: BUSL-1.1

import (
	"encoding/json"
	"flag"
	"fmt"
	"strings"

	"github.com/mitchellh/cli"
	"github.com/ryanuber/columnize"

	"github.com/hashicorp/go-bexpr"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/command/flags"
)

const (
	PrettyFormat string = "pretty"
	JSONFormat   string = "json"
)

func getSupportedFormats() []string {
	return []string{PrettyFormat, JSONFormat}
}

func formatIsValid(f string) bool {
	for _, format := range getSupportedFormats() {
		if f == format {
			return true
		}
	}
	return false
}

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

	format string
	filter string
}

func (c *cmd) init() {
	c.flags = flag.NewFlagSet("", flag.ContinueOnError)

	c.flags.StringVar(
		&c.format,
		"format",
		PrettyFormat,
		fmt.Sprintf("Output format {%s} (default: %s)", strings.Join(getSupportedFormats(), "|"), PrettyFormat),
	)

	c.flags.StringVar(&c.filter, "filter", "", "go-bexpr filter string to filter the response")

	c.http = &flags.HTTPFlags{}
	flags.Merge(c.flags, c.http.ClientFlags())
	flags.Merge(c.flags, c.http.ServerFlags())
	flags.Merge(c.flags, c.http.PartitionFlag())
	c.help = flags.Usage(help, c.flags)
}

func (c *cmd) Run(args []string) int {
	if err := c.flags.Parse(args); err != nil {
		return 1
	}

	if !formatIsValid(c.format) {
		c.UI.Error(fmt.Sprintf("Invalid format, valid formats are {%s}", strings.Join(getSupportedFormats(), "|")))
		return 1
	}

	client, err := c.http.APIClient()
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error connecting to Consul agent: %s", err))
		return 1
	}

	importedServicesResp, _, err := client.ImportedServices(nil)
	if err != nil {
		c.UI.Error(fmt.Sprintf("Error reading imported services: %v", err))
		return 1
	}

	// Apply filter if provided
	if c.filter != "" {
		var filterType []api.ImportedService
		filter, err := bexpr.CreateFilter(c.filter, nil, filterType)
		if err != nil {
			c.UI.Error(fmt.Sprintf("Error creating filter: %s", err))
			return 1
		}

		raw, err := filter.Execute(importedServicesResp.ImportedServices)
		if err != nil {
			c.UI.Error(fmt.Sprintf("Error filtering response: %s", err))
			return 1
		}

		importedServicesResp.ImportedServices = raw.([]api.ImportedService)
	}

	if len(importedServicesResp.ImportedServices) == 0 {
		c.UI.Info(fmt.Sprintf("No imported services found for partition %q", importedServicesResp.Partition))
		return 0
	}

	switch c.format == JSONFormat {
	case true:
		output, err := json.MarshalIndent(importedServicesResp, "", "    ")
		if err != nil {
			c.UI.Error(fmt.Sprintf("Error marshalling JSON: %s", err))
			return 1
		}
		c.UI.Output(string(output))
		return 0
	default:
		c.UI.Output(formatImportedServices(importedServicesResp))
	}

	return 0
}

func formatImportedServices(resp *api.ImportedServicesResponse) string {
	result := make([]string, 0, len(resp.ImportedServices)+1)

	// Header
	if len(resp.ImportedServices) > 0 && resp.ImportedServices[0].Namespace != "" {
		result = append(result, "Service\x1fSource Partition\x1fNamespace")
	} else {
		result = append(result, "Service\x1fSource Partition")
	}

	// Rows
	for _, impService := range resp.ImportedServices {
		if impService.Namespace != "" {
			row := fmt.Sprintf("%s\x1f%s\x1f%s",
				impService.Service,
				impService.SourcePartition,
				impService.Namespace,
			)
			result = append(result, row)
		} else {
			result = append(result, fmt.Sprintf("%s\x1f%s", impService.Service, impService.SourcePartition))
		}
	}

	return columnize.Format(result, &columnize.Config{Delim: string([]byte{0x1f})})
}

func (c *cmd) Synopsis() string {
	return synopsis
}

func (c *cmd) Help() string {
	return flags.Usage(c.help, nil)
}

const (
	synopsis = "Lists imported services"
	help     = `
Usage: consul services imported-services [options]

  Lists all services imported into the specified partition from other 
  partitions in the same datacenter or from peers. Use the -partition 
  flag to specify which partition to query. Requires Consul Enterprise.

  Example:

    $ consul services imported-services -partition=downstream

  Example with filter:

    $ consul services imported-services -partition=downstream -filter='Service == "web"'

  Example with JSON output:

    $ consul services imported-services -partition=downstream -format=json
`
)
