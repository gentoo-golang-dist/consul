// +build consulent

package namespace

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
)

func PrintJSON(ns interface{}, ui cli.Ui) int {
	b, err := json.MarshalIndent(ns, "", "   ")
	if err != nil {
		ui.Error("Failed to encode output data")
		return 1
	}

	ui.Info(string(b))
	return 0
}

func Print(ns *api.Namespace, ui cli.Ui, showMeta bool) {
	print(ns, ui, showMeta, true)
}

func PrintAll(namespaces []*api.Namespace, ui cli.Ui, showMeta bool) {
	for _, ns := range namespaces {
		ui.Info(fmt.Sprintf("%s:", ns.Name))
		print(ns, ui, showMeta, false)
	}
}

func print(ns *api.Namespace, ui cli.Ui, showMeta bool, showName bool) {
	indent := "   "
	if showName {
		indent = ""
	}

	if showName {
		ui.Info(fmt.Sprintf("Name: %s", ns.Name))
	}
	ui.Info(fmt.Sprintf("%sDescription:", indent))
	if len(ns.Description) > 0 {
		for _, line := range strings.Split(ns.Description, "\n") {
			ui.Info(fmt.Sprintf("%s   %s", indent, strings.TrimSpace(line)))
		}
	}
	if ns.ACLs != nil && (len(ns.ACLs.PolicyDefaults) > 0 || len(ns.ACLs.RoleDefaults) > 0) {
		ui.Info(fmt.Sprintf("%sACLs:", indent))
		if len(ns.ACLs.PolicyDefaults) > 0 {
			ui.Info(fmt.Sprintf("%s   Default Policies:", indent))
			for _, link := range ns.ACLs.PolicyDefaults {
				ui.Info(fmt.Sprintf("%s      %s / %s", indent, link.ID, link.Name))
			}
		}
		if len(ns.ACLs.RoleDefaults) > 0 {
			ui.Info(fmt.Sprintf("%s   Default Roles:", indent))
			for _, link := range ns.ACLs.RoleDefaults {
				ui.Info(fmt.Sprintf("%s      %s / %s", indent, link.ID, link.Name))
			}
		}
	}
	if ns.DeletedAt != nil {
		ui.Info(fmt.Sprintf("%sDeleted At: %v", indent, ns.DeletedAt))
	}
	if showMeta {
		ui.Info(fmt.Sprintf("%sCreate Index: %d", indent, ns.CreateIndex))
		ui.Info(fmt.Sprintf("%sModify Index: %d", indent, ns.ModifyIndex))
	}
}
