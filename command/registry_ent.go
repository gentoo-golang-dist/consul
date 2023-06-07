//go:build consulent
// +build consulent

package command

import (
	mcli "github.com/mitchellh/cli"

	"github.com/hashicorp/consul/command/cli"
	"github.com/hashicorp/consul/command/license"
	licenseget "github.com/hashicorp/consul/command/license/get"
	licenseinspect "github.com/hashicorp/consul/command/license/inspect"
	licenseput "github.com/hashicorp/consul/command/license/put"
	licensereset "github.com/hashicorp/consul/command/license/reset"
	"github.com/hashicorp/consul/command/namespace"
	nscreate "github.com/hashicorp/consul/command/namespace/create"
	nsdelete "github.com/hashicorp/consul/command/namespace/delete"
	nslist "github.com/hashicorp/consul/command/namespace/list"
	nsread "github.com/hashicorp/consul/command/namespace/read"
	nsupdate "github.com/hashicorp/consul/command/namespace/update"
	nswrite "github.com/hashicorp/consul/command/namespace/write"
	"github.com/hashicorp/consul/command/operator/area"
	areacreate "github.com/hashicorp/consul/command/operator/area/create"
	areadel "github.com/hashicorp/consul/command/operator/area/del"
	areajoin "github.com/hashicorp/consul/command/operator/area/join"
	arealist "github.com/hashicorp/consul/command/operator/area/list"
	areamembers "github.com/hashicorp/consul/command/operator/area/members"
	areaupdate "github.com/hashicorp/consul/command/operator/area/update"
	"github.com/hashicorp/consul/command/operator/audit"
	audithash "github.com/hashicorp/consul/command/operator/audit/hash"
	"github.com/hashicorp/consul/command/partition"
	partitioncreate "github.com/hashicorp/consul/command/partition/create"
	partitiondelete "github.com/hashicorp/consul/command/partition/delete"
	partitionlist "github.com/hashicorp/consul/command/partition/list"
	partitionread "github.com/hashicorp/consul/command/partition/read"
	partitionupdate "github.com/hashicorp/consul/command/partition/update"
	partitionwrite "github.com/hashicorp/consul/command/partition/write"
	snapagent "github.com/hashicorp/consul/command/snapshot/agent"
	consulversion "github.com/hashicorp/consul/version"
)

func registerEnterpriseCommands(ui cli.Ui, registry map[string]mcli.CommandFactory) {
	verHuman := consulversion.GetHumanVersion()

	registerCommands(ui, registry,
		entry{"operator area", func(ui cli.Ui) (cli.Command, error) { return area.New(), nil }},
		entry{"operator area create", func(ui cli.Ui) (cli.Command, error) { return areacreate.New(ui), nil }},
		entry{"operator area list", func(ui cli.Ui) (cli.Command, error) { return arealist.New(ui), nil }},
		entry{"operator area update", func(ui cli.Ui) (cli.Command, error) { return areaupdate.New(ui), nil }},
		entry{"operator area delete", func(ui cli.Ui) (cli.Command, error) { return areadel.New(ui), nil }},
		entry{"operator area members", func(ui cli.Ui) (cli.Command, error) { return areamembers.New(ui), nil }},
		entry{"operator area join", func(ui cli.Ui) (cli.Command, error) { return areajoin.New(ui), nil }},
		entry{"operator audit", func(ui cli.Ui) (cli.Command, error) { return audit.New(), nil }},
		entry{"operator audit hash", func(ui cli.Ui) (cli.Command, error) { return audithash.New(ui), nil }},
		entry{"snapshot agent", func(ui cli.Ui) (cli.Command, error) { return snapagent.New(ui, verHuman, MakeShutdownCh()), nil }},
		entry{"license", func(ui cli.Ui) (cli.Command, error) { return license.New(), nil }},
		entry{"license get", func(ui cli.Ui) (cli.Command, error) { return licenseget.New(ui), nil }},
		entry{"license put", func(ui cli.Ui) (cli.Command, error) { return licenseput.New(ui), nil }},
		entry{"license reset", func(ui cli.Ui) (cli.Command, error) { return licensereset.New(ui), nil }},
		entry{"license inspect", func(ui cli.Ui) (cli.Command, error) { return licenseinspect.New(ui) }},
		entry{"namespace", func(ui cli.Ui) (cli.Command, error) { return namespace.New(), nil }},
		entry{"namespace create", func(ui cli.Ui) (cli.Command, error) { return nscreate.New(ui), nil }},
		entry{"namespace delete", func(ui cli.Ui) (cli.Command, error) { return nsdelete.New(ui), nil }},
		entry{"namespace read", func(ui cli.Ui) (cli.Command, error) { return nsread.New(ui), nil }},
		entry{"namespace list", func(ui cli.Ui) (cli.Command, error) { return nslist.New(ui), nil }},
		entry{"namespace update", func(ui cli.Ui) (cli.Command, error) { return nsupdate.New(ui), nil }},
		entry{"namespace write", func(ui cli.Ui) (cli.Command, error) { return nswrite.New(ui), nil }},
		entry{"partition", func(ui cli.Ui) (cli.Command, error) { return partition.New(), nil }},
		entry{"partition create", func(ui cli.Ui) (cli.Command, error) { return partitioncreate.New(ui), nil }},
		entry{"partition list", func(ui cli.Ui) (cli.Command, error) { return partitionlist.New(ui), nil }},
		entry{"partition delete", func(ui cli.Ui) (cli.Command, error) { return partitiondelete.New(ui), nil }},
		entry{"partition read", func(ui cli.Ui) (cli.Command, error) { return partitionread.New(ui), nil }},
		entry{"partition write", func(ui cli.Ui) (cli.Command, error) { return partitionwrite.New(ui), nil }},
		entry{"partition update", func(ui cli.Ui) (cli.Command, error) { return partitionupdate.New(ui), nil }},
	)
}
