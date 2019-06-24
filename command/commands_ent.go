package command

import (
	license "github.com/hashicorp/consul/command/license"
	licenseget "github.com/hashicorp/consul/command/license/get"
	licenseput "github.com/hashicorp/consul/command/license/put"
	licensereset "github.com/hashicorp/consul/command/license/reset"
	area "github.com/hashicorp/consul/command/operator/area"
	areacreate "github.com/hashicorp/consul/command/operator/area/create"
	areadel "github.com/hashicorp/consul/command/operator/area/del"
	areajoin "github.com/hashicorp/consul/command/operator/area/join"
	arealist "github.com/hashicorp/consul/command/operator/area/list"
	areamembers "github.com/hashicorp/consul/command/operator/area/members"
	areaupdate "github.com/hashicorp/consul/command/operator/area/update"
	snapagent "github.com/hashicorp/consul/command/snapshot/agent"
	consulversion "github.com/hashicorp/consul/version"

	"github.com/mitchellh/cli"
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
}
