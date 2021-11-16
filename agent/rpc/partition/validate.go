//go:build consulent
// +build consulent

package partition

import (
	"fmt"
	"strings"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func ValidateNameForWrite(entity, name string) error {
	switch name {
	case "system", "universal", "consul", "operator", "root":
		return fmt.Errorf("%s %q is reserved for future internal use", entity, name)
	default:
		if !acl.IsValidTenancyName(name) {
			return fmt.Errorf("%s name %q is not a valid DNS hostname", entity, name)
		}
		return nil
	}
}

func ValidateNameForDelete(entity, name string) error {
	if err := ValidateNameForWrite(entity, name); err != nil {
		return err
	}
	if name == pbnamespace.DefaultName {
		return fmt.Errorf("The %q %s is not allowed to be deleted.", pbnamespace.DefaultName, strings.ToLower(entity))
	}
	return nil
}
