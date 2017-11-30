package command

import (
	area "github.com/hashicorp/consul/command/operator/area"
	areacreate "github.com/hashicorp/consul/command/operator/area/create"
	areadel "github.com/hashicorp/consul/command/operator/area/del"
	areajoin "github.com/hashicorp/consul/command/operator/area/join"
	arealist "github.com/hashicorp/consul/command/operator/area/list"
	areamembers "github.com/hashicorp/consul/command/operator/area/members"
	areaupdate "github.com/hashicorp/consul/command/operator/area/update"

	"github.com/mitchellh/cli"
)

func init() {
	Register("operator area", func(ui cli.Ui) (cli.Command, error) { return area.New(), nil })
	Register("operator area create", func(ui cli.Ui) (cli.Command, error) { return areacreate.New(ui), nil })
	Register("operator area list", func(ui cli.Ui) (cli.Command, error) { return arealist.New(ui), nil })
	Register("operator area update", func(ui cli.Ui) (cli.Command, error) { return areaupdate.New(ui), nil })
	Register("operator area delete", func(ui cli.Ui) (cli.Command, error) { return areadel.New(ui), nil })
	Register("operator area members", func(ui cli.Ui) (cli.Command, error) { return areamembers.New(ui), nil })
	Register("operator area join", func(ui cli.Ui) (cli.Command, error) { return areajoin.New(ui), nil })
}
