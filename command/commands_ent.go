//go:build consulent
// +build consulent

package command

import (
	"github.com/hashicorp/consul/command/cli"
	license "github.com/hashicorp/consul/command/license"
	licenseget "github.com/hashicorp/consul/command/license/get"
	licenseinspect "github.com/hashicorp/consul/command/license/inspect"
	licenseput "github.com/hashicorp/consul/command/license/put"
	licensereset "github.com/hashicorp/consul/command/license/reset"
	namespace "github.com/hashicorp/consul/command/namespace"
	nscreate "github.com/hashicorp/consul/command/namespace/create"
	nsdelete "github.com/hashicorp/consul/command/namespace/delete"
	nslist "github.com/hashicorp/consul/command/namespace/list"
	nsread "github.com/hashicorp/consul/command/namespace/read"
	nsupdate "github.com/hashicorp/consul/command/namespace/update"
	nswrite "github.com/hashicorp/consul/command/namespace/write"
	area "github.com/hashicorp/consul/command/operator/area"
	areacreate "github.com/hashicorp/consul/command/operator/area/create"
	areadel "github.com/hashicorp/consul/command/operator/area/del"
	areajoin "github.com/hashicorp/consul/command/operator/area/join"
	arealist "github.com/hashicorp/consul/command/operator/area/list"
	areamembers "github.com/hashicorp/consul/command/operator/area/members"
	areaupdate "github.com/hashicorp/consul/command/operator/area/update"
	"github.com/hashicorp/consul/command/partition"
	partitioncreate "github.com/hashicorp/consul/command/partition/create"
	partitiondelete "github.com/hashicorp/consul/command/partition/delete"
	partitionlist "github.com/hashicorp/consul/command/partition/list"
	partitionread "github.com/hashicorp/consul/command/partition/read"
	partitionwrite "github.com/hashicorp/consul/command/partition/write"
	snapagent "github.com/hashicorp/consul/command/snapshot/agent"
	consulversion "github.com/hashicorp/consul/version"
)

func init() {
	verHuman := consulversion.GetHumanVersion()

	Register("operator area", func(ui cli.Ui) (cli.Command, error) { return area.New(), nil })
	Register("operator area create", func(ui cli.Ui) (cli.Command, error) { return areacreate.New(ui), nil })
	Register("operator area list", func(ui cli.Ui) (cli.Command, error) { return arealist.New(ui), nil })
	Register("operator area update", func(ui cli.Ui) (cli.Command, error) { return areaupdate.New(ui), nil })
	Register("operator area delete", func(ui cli.Ui) (cli.Command, error) { return areadel.New(ui), nil })
	Register("operator area members", func(ui cli.Ui) (cli.Command, error) { return areamembers.New(ui), nil })
	Register("operator area join", func(ui cli.Ui) (cli.Command, error) { return areajoin.New(ui), nil })
	Register("snapshot agent", func(ui cli.Ui) (cli.Command, error) { return snapagent.New(ui, verHuman, MakeShutdownCh()), nil })
	Register("license", func(ui cli.Ui) (cli.Command, error) { return license.New(), nil })
	Register("license get", func(ui cli.Ui) (cli.Command, error) { return licenseget.New(ui), nil })
	Register("license put", func(ui cli.Ui) (cli.Command, error) { return licenseput.New(ui), nil })
	Register("license reset", func(ui cli.Ui) (cli.Command, error) { return licensereset.New(ui), nil })
	Register("license inspect", func(ui cli.Ui) (cli.Command, error) { return licenseinspect.New(ui) })
	Register("namespace", func(ui cli.Ui) (cli.Command, error) { return namespace.New(), nil })
	Register("namespace create", func(ui cli.Ui) (cli.Command, error) { return nscreate.New(ui), nil })
	Register("namespace delete", func(ui cli.Ui) (cli.Command, error) { return nsdelete.New(ui), nil })
	Register("namespace read", func(ui cli.Ui) (cli.Command, error) { return nsread.New(ui), nil })
	Register("namespace list", func(ui cli.Ui) (cli.Command, error) { return nslist.New(ui), nil })
	Register("namespace update", func(ui cli.Ui) (cli.Command, error) { return nsupdate.New(ui), nil })
	Register("namespace write", func(ui cli.Ui) (cli.Command, error) { return nswrite.New(ui), nil })
	Register("admin-partition", func(ui cli.Ui) (cli.Command, error) { return partition.New(), nil })
	Register("admin-partition create", func(ui cli.Ui) (cli.Command, error) { return partitioncreate.New(ui), nil })
	Register("admin-partition list", func(ui cli.Ui) (cli.Command, error) { return partitionlist.New(ui), nil })
	Register("admin-partition delete", func(ui cli.Ui) (cli.Command, error) { return partitiondelete.New(ui), nil })
	Register("admin-partition read", func(ui cli.Ui) (cli.Command, error) { return partitionread.New(ui), nil })
	Register("admin-partition write", func(ui cli.Ui) (cli.Command, error) { return partitionwrite.New(ui), nil })
}
