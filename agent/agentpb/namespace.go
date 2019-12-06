// +build consulent

package agentpb

import (
	"time"

	"github.com/hashicorp/consul/lib"
)

const (
	NamespaceDefaultName  string = "default"
	NamespaceWildcardName string = "*"
)

func (msg *Namespace) UnmarshalJSON(data []byte) error {
	type Alias Namespace
	aux := struct {
		DeletedAtSnake *time.Time `json:"deleted_at"`
		*Alias
	}{
		Alias: (*Alias)(msg),
	}

	if err := lib.UnmarshalJSON(data, &aux); err != nil {
		return err
	}

	// override with the snake case version when the canonical version is unset
	if msg.DeletedAt == nil {
		msg.DeletedAt = aux.DeletedAtSnake
	}
	return nil
}

func (msg *NamespaceACLConfig) UnmarshalJSON(data []byte) error {
	type Alias NamespaceACLConfig
	aux := struct {
		PolicyDefaultsSnake []ACLLink `json:"policy_defaults"`
		RoleDefaultsSnake   []ACLLink `json:"role_defaults"`
		*Alias
	}{
		Alias: (*Alias)(msg),
	}

	if err := lib.UnmarshalJSON(data, &aux); err != nil {
		return err
	}

	// override with the snake case versions when the canonical versions are unset
	if msg.PolicyDefaults == nil {
		msg.PolicyDefaults = aux.PolicyDefaultsSnake
	}
	if msg.RoleDefaults == nil {
		msg.RoleDefaults = aux.RoleDefaultsSnake
	}
	return nil
}

func (msg *Namespace) IsActive() bool {
	return msg.DeletedAt == nil || msg.DeletedAt.IsZero()
}
