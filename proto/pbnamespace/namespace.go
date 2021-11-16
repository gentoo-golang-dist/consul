//go:build consulent
// +build consulent

package pbnamespace

import (
	"strings"
	"time"

	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/pbacl"
	"github.com/hashicorp/consul/proto/pbpartition"
)

const (
	DefaultName  string = "default"
	WildcardName string = "*"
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
		PolicyDefaultsSnake []pbacl.ACLLink `json:"policy_defaults"`
		RoleDefaultsSnake   []pbacl.ACLLink `json:"role_defaults"`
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

func (msg *Namespace) PartitionOrDefault() string {
	if msg == nil || msg.Partition == "" {
		return pbpartition.DefaultName
	}

	return strings.ToLower(msg.Partition)
}

func (msg *NamespaceDeletionStatus) PartitionOrDefault() string {
	if msg == nil || msg.Partition == "" {
		return pbpartition.DefaultName
	}

	return strings.ToLower(msg.Partition)
}
