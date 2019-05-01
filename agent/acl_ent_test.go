// +build consulent

package agent

import (
	"github.com/hashicorp/consul/agent/license"
)

func (a *TestACLAgent) FeatureCheck(features license.Features, allowPrevious, emitLog bool) error {
	return nil
}

func (a *TestACLAgent) License() (*license.License, error) {
	return nil, nil
}
