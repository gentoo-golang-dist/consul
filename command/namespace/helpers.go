//go:build consulent
// +build consulent

package namespace

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mitchellh/cli"

	"github.com/hashicorp/consul/api"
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
	if len(ns.Description) > 0 {
		ui.Info(fmt.Sprintf("%sDescription:", indent))
		for _, line := range strings.Split(ns.Description, "\n") {
			ui.Info(fmt.Sprintf("%s   %s", indent, strings.TrimSpace(line)))
		}
	}
	if ns.Partition != "" {
		ui.Info(fmt.Sprintf("%sPartition:   %s", indent, ns.Partition))
	}
	if len(ns.Meta) > 0 {
		ui.Info(fmt.Sprintf("%sMeta:", indent))
		maxKeyLength := 0

		// determine sizing for the key and value fields
		for k := range ns.Meta {
			keyLength := len(k)

			if keyLength > maxKeyLength {
				maxKeyLength = keyLength
			}
		}

		// now output them with appropriate sizing
		for k, v := range ns.Meta {
			// this looks weird but in order to get the keys left justified with a colon immediately following
			// we have to pass the ":" in the argument that is left justified
			ui.Info(fmt.Sprintf("%s   %-*s %s", indent, maxKeyLength+1, k+":", v))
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
