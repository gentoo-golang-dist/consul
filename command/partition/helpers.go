//go:build consulent
// +build consulent

package partition

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
)

func PrintJSON(p interface{}, ui cli.Ui) int {
	b, err := json.MarshalIndent(p, "", "   ")
	if err != nil {
		ui.Error("Failed to encode output data")
		return 1
	}

	ui.Info(string(b))
	return 0
}

func Print(p *api.AdminPartition, ui cli.Ui, showMeta bool) {
	print(p, ui, showMeta, true)
}

func PrintAll(partitions *api.AdminPartitions, ui cli.Ui, showMeta bool) {
	for _, p := range partitions.Partitions {
		ui.Info(fmt.Sprintf("%s:", p.Name))
		print(p, ui, showMeta, false)
	}
}

func print(p *api.AdminPartition, ui cli.Ui, showMeta bool, showName bool) {
	indent := "   "
	if showName {
		indent = ""
	}

	if showName {
		ui.Info(fmt.Sprintf("Name: %s", p.Name))
	}
	if len(p.Description) > 0 {
		ui.Info(fmt.Sprintf("%sDescription:", indent))
		for _, line := range strings.Split(p.Description, "\n") {
			ui.Info(fmt.Sprintf("%s   %s", indent, strings.TrimSpace(line)))
		}
	}
	if p.DeletedAt != nil {
		ui.Info(fmt.Sprintf("%sDeleted At: %v", indent, p.DeletedAt))
	}
	if showMeta {
		ui.Info(fmt.Sprintf("%sCreate Index: %d", indent, p.CreateIndex))
		ui.Info(fmt.Sprintf("%sModify Index: %d", indent, p.ModifyIndex))
	}
}
