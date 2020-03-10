// +build consulent

package agent

import (
	"github.com/hashicorp/consul-licensing/license"
)

type enterpriseDelegate interface {
	FeatureCheck(features license.Features, allowPrevious, emitLog bool) error
	License() (*license.License, error)
}
