//go:build consulent

package expander

import (
	"github.com/hashicorp/consul/internal/multicluster/internal/controllers/exportedservices/expander/expander_ent"
)

func New() *expander_ent.SamenessGroupExpander {
	return expander_ent.New()
}
