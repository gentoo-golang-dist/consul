//go:build consulent
// +build consulent

package structs

import (
	"errors"
	"github.com/hashicorp/consul/acl"
	"golang.org/x/time/rate"
)

const (
	DefaultPartitionName = "default"
	DefaultNamespaceName = "default"
)

type readWriteRatesConfig struct {
	ReadRate  rate.Limit
	WriteRate rate.Limit
}

type RateLimitIPConfigEntry struct {
	// Kind of the config entry. This will be set to structs.RateLimitIPConfig
	Kind string
	Name string
	Mode string // {permissive, enforcing, disabled}

	Meta               map[string]string `json:",omitempty"`
	acl.EnterpriseMeta `hcl:",squash" mapstructure:",squash"`
	RaftIndex

	// overall limits
	ReadRate  rate.Limit
	WriteRate rate.Limit

	//limits specific to a type of call
	ACL            *readWriteRatesConfig `json:",omitempty"`
	Catalog        *readWriteRatesConfig `json:",omitempty"`
	ConfigEntry    *readWriteRatesConfig `json:",omitempty"`
	ConnectCA      *readWriteRatesConfig `json:",omitempty"`
	Coordinate     *readWriteRatesConfig `json:",omitempty"`
	DiscoveryChain *readWriteRatesConfig `json:",omitempty"`
	Health         *readWriteRatesConfig `json:",omitempty"`
	Intention      *readWriteRatesConfig `json:",omitempty"`
	KV             *readWriteRatesConfig `json:",omitempty"`
	Tenancy        *readWriteRatesConfig `json:",omitempty"`
	PreparedQuery  *readWriteRatesConfig `json:",omitempty"`
	Session        *readWriteRatesConfig `json:",omitempty"`
	Txn            *readWriteRatesConfig `json:",omitempty"`
}

func (r *RateLimitIPConfigEntry) GetKind() string {
	return RateLimitIPConfig
}
func (r *RateLimitIPConfigEntry) GetName() string {
	if r == nil {
		return ""
	}
	return r.Name
}
func (r *RateLimitIPConfigEntry) GetMeta() map[string]string {
	if r == nil {
		return nil
	}
	return r.Meta
}
func (r *RateLimitIPConfigEntry) GetEnterpriseMeta() *acl.EnterpriseMeta {
	if r == nil {
		return nil
	}

	return &r.EnterpriseMeta
}
func (r *RateLimitIPConfigEntry) GetRaftIndex() *RaftIndex {
	if r == nil {
		return &RaftIndex{}
	}

	return &r.RaftIndex
}

func (r *RateLimitIPConfigEntry) Normalize() error {
	if r == nil {
		return nil
	}
	if r.EnterpriseMeta.Namespace == "" {
		r.EnterpriseMeta.Namespace = DefaultNamespaceName
	}
	if r.EnterpriseMeta.Partition == "" {
		r.EnterpriseMeta.Partition = DefaultPartitionName
	}
	return nil
}

func (r *RateLimitIPConfigEntry) Validate() error {
	if err := validateConfigEntryMeta(r.Meta); err != nil {
		return err
	}
	if err := validateEnterpriseConfigEntryMeta(r.EnterpriseMeta); err != nil {
		return err
	}
	if err := validateNonNegativeFieldVals(r); err != nil {
		return err
	}
	return nil
}

func (r *RateLimitIPConfigEntry) CanRead(authz acl.Authorizer) error {
	var authzContext acl.AuthorizerContext
	r.FillAuthzContext(&authzContext)
	return authz.ToAllowAuthorizer().OperatorReadAllowed(&authzContext)
}

func (r *RateLimitIPConfigEntry) CanWrite(authz acl.Authorizer) error {
	var authzContext acl.AuthorizerContext
	r.FillAuthzContext(&authzContext)
	return authz.ToAllowAuthorizer().OperatorWriteAllowed(&authzContext)
}

func validateEnterpriseConfigEntryMeta(meta acl.EnterpriseMeta) error {
	if meta.Namespace != DefaultNamespaceName {
		return errors.New("We only support default namespace")
	}
	if meta.Partition != DefaultPartitionName {
		return errors.New("We only support default partition")
	}
	return nil
}

func validateNonNegativeFieldVals(r *RateLimitIPConfigEntry) error {
	if r.ReadRate < 0 {
		return errors.New("Read rate can not be negative")
	}
	if r.WriteRate < 0 {
		return errors.New("Write rate can not be negative")
	}
	if r.ACL != nil {
		if r.ACL.ReadRate < 0 {
			return errors.New("Read rate in ACL can not be negative")
		}
		if r.ACL.WriteRate < 0 {
			return errors.New("Write rate in ACL can not be negative")
		}
	}
	if r.Catalog != nil {
		if r.Catalog.ReadRate < 0 {
			return errors.New("Read rate in Catalog can not be negative")
		}
		if r.Catalog.WriteRate < 0 {
			return errors.New("Write rate in Catalog can not be negative")
		}
	}
	if r.ConfigEntry != nil {
		if r.ConfigEntry.ReadRate < 0 {
			return errors.New("Read rate in ConfigEntry can not be negative")
		}
		if r.ConfigEntry.WriteRate < 0 {
			return errors.New("Write rate in ConfigEntry can not be negative")
		}
	}
	if r.ConnectCA != nil {
		if r.ConnectCA.ReadRate < 0 {
			return errors.New("Read rate in ConnectCA can not be negative")
		}
		if r.ConnectCA.WriteRate < 0 {
			return errors.New("Write rate in ConnectCA can not be negative")
		}
	}
	if r.Coordinate != nil {
		if r.Coordinate.ReadRate < 0 {
			return errors.New("Read rate in Coordinate can not be negative")
		}
		if r.Coordinate.WriteRate < 0 {
			return errors.New("Write rate in Coordinate can not be negative")
		}
	}
	if r.DiscoveryChain != nil {
		if r.DiscoveryChain.ReadRate < 0 {
			return errors.New("Read rate in DiscoveryChain can not be negative")
		}
		if r.DiscoveryChain.WriteRate < 0 {
			return errors.New("Write rate in DiscoveryChain can not be negative")
		}
	}
	if r.Health != nil {
		if r.Health.ReadRate < 0 {
			return errors.New("Read rate in Health can not be negative")
		}
		if r.Health.WriteRate < 0 {
			return errors.New("Write rate in Health can not be negative")
		}
	}
	if r.Intention != nil {
		if r.Intention.ReadRate < 0 {
			return errors.New("Read rate in Intention can not be negative")
		}
		if r.Intention.WriteRate < 0 {
			return errors.New("Write rate in Intention can not be negative")
		}
	}
	if r.KV != nil {
		if r.KV.ReadRate < 0 {
			return errors.New("Read rate in KV can not be negative")
		}
		if r.KV.WriteRate < 0 {
			return errors.New("Write rate in KV can not be negative")
		}
	}
	if r.Tenancy != nil {
		if r.Tenancy.ReadRate < 0 {
			return errors.New("Read rate in Tenancy can not be negative")
		}
		if r.Tenancy.WriteRate < 0 {
			return errors.New("Write rate in Tenancy can not be negative")
		}
	}
	if r.PreparedQuery != nil {
		if r.PreparedQuery.ReadRate < 0 {
			return errors.New("Read rate in PreparedQuery can not be negative")
		}
		if r.PreparedQuery.WriteRate < 0 {
			return errors.New("Write rate in PreparedQuery can not be negative")
		}
	}
	if r.Session != nil {
		if r.Session.ReadRate < 0 {
			return errors.New("Read rate in Session can not be negative")
		}
		if r.Session.WriteRate < 0 {
			return errors.New("Write rate in Session can not be negative")
		}
	}
	if r.Txn != nil {
		if r.Txn.ReadRate < 0 {
			return errors.New("Read rate in Txn can not be negative")
		}
		if r.Txn.WriteRate < 0 {
			return errors.New("Write rate in Txn can not be negative")
		}
	}

	return nil
}
