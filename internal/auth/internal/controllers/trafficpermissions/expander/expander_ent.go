//go:build consulent

package expander

import "github.com/hashicorp/consul/internal/auth/internal/controllers/trafficpermissions/expander/expander_ent"

func GetSamenessGroupExpander() *expander_ent.SamenessGroupExpander {
	return expander_ent.New()
}
