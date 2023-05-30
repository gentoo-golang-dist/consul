//go:build consulent

package structs

import (
	"errors"
	"fmt"
	"github.com/hashicorp/consul/acl"
	"golang.org/x/time/rate"
	"reflect"
)

const (
	DefaultPartitionName = "default"
	DefaultNamespaceName = "default"
)

type OperationCategory string

const (
	OperationCategoryACL             OperationCategory = "ACL"
	OperationCategoryCatalog         OperationCategory = "Catalog"
	OperationCategoryConfigEntry     OperationCategory = "ConfigEntry"
	OperationCategoryConnectCA       OperationCategory = "ConnectCA"
	OperationCategoryCoordinate      OperationCategory = "Coordinate"
	OperationCategoryDiscoveryChain  OperationCategory = "DiscoveryChain"
	OperationCategoryServerDiscovery OperationCategory = "ServerDiscovery"
	OperationCategoryHealth          OperationCategory = "Health"
	OperationCategoryIntention       OperationCategory = "Intention"
	OperationCategoryKV              OperationCategory = "KV"
	OperationCategoryTenancy         OperationCategory = "Tenancy"
	OperationCategoryPreparedQuery   OperationCategory = "PreparedQuery"
	OperationCategorySession         OperationCategory = "Session"
	OperationCategoryTxn             OperationCategory = "Txn"
	OperationCategoryAutoConfig      OperationCategory = "AutoConfig"
	OperationCategoryFederationState OperationCategory = "FederationState"
	OperationCategoryInternal        OperationCategory = "Internal"
	OperationCategoryPeerStream      OperationCategory = "PeerStream"
	OperationCategoryPeering         OperationCategory = "Peering"
	OperationCategoryPartition       OperationCategory = "Partition"
	OperationCategoryDataPlane       OperationCategory = "DataPlane"
	OperationCategoryDNS             OperationCategory = "DNS"
	OperationCategorySubscribe       OperationCategory = "Subscribe"
	OperationCategoryResource        OperationCategory = "Resource"
)

var OperationCategoryList = []OperationCategory{
	OperationCategoryACL,
	OperationCategoryCatalog,
	OperationCategoryConfigEntry,
	OperationCategoryConnectCA,
	OperationCategoryCoordinate,
	OperationCategoryDiscoveryChain,
	OperationCategoryServerDiscovery,
	OperationCategoryHealth,
	OperationCategoryIntention,
	OperationCategoryKV,
	OperationCategoryTenancy,
	OperationCategoryPreparedQuery,
	OperationCategorySession,
	OperationCategoryTxn,
	OperationCategoryAutoConfig,
	OperationCategoryFederationState,
	OperationCategoryInternal,
	OperationCategoryPeerStream,
	OperationCategoryPeering,
	OperationCategoryPartition,
	OperationCategoryDataPlane,
	OperationCategoryDNS,
	OperationCategorySubscribe,
	OperationCategoryResource,
}

type ReadWriteRatesConfig struct {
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
	//limits specific to a type of call
	ACL             *ReadWriteRatesConfig `json:",omitempty"`
	Catalog         *ReadWriteRatesConfig `json:",omitempty"`
	ConfigEntry     *ReadWriteRatesConfig `json:",omitempty"`
	ConnectCA       *ReadWriteRatesConfig `json:",omitempty"`
	Coordinate      *ReadWriteRatesConfig `json:",omitempty"`
	DiscoveryChain  *ReadWriteRatesConfig `json:",omitempty"`
	Health          *ReadWriteRatesConfig `json:",omitempty"`
	Intention       *ReadWriteRatesConfig `json:",omitempty"`
	KV              *ReadWriteRatesConfig `json:",omitempty"`
	Tenancy         *ReadWriteRatesConfig `json:",omitempty"`
	PreparedQuery   *ReadWriteRatesConfig `json:",omitempty"`
	Session         *ReadWriteRatesConfig `json:",omitempty"`
	Txn             *ReadWriteRatesConfig `json:",omitempty"`
	ServerDiscovery *ReadWriteRatesConfig `json:",omitempty"`
	AutoConfig      *ReadWriteRatesConfig `json:",omitempty"`
	FederationState *ReadWriteRatesConfig `json:",omitempty"`
	Internal        *ReadWriteRatesConfig `json:",omitempty"`
	PeerStream      *ReadWriteRatesConfig `json:",omitempty"`
	Peering         *ReadWriteRatesConfig `json:",omitempty"`
	Partition       *ReadWriteRatesConfig `json:",omitempty"`
	DataPlane       *ReadWriteRatesConfig `json:",omitempty"`
	DNS             *ReadWriteRatesConfig `json:",omitempty"`
	Subscribe       *ReadWriteRatesConfig `json:",omitempty"`
	Resource        *ReadWriteRatesConfig `json:",omitempty"`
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

func (r *RateLimitIPConfigEntry) ForEachCategory(f func(name string, v *ReadWriteRatesConfig) error) error {
	v := reflect.ValueOf(*r)
	typeOfS := v.Type()

	for i := 0; i < v.NumField(); i++ {
		name := typeOfS.Field(i).Name
		val, ok := v.Field(i).Interface().(*ReadWriteRatesConfig)
		if ok {
			err := f(name, val)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func validateNonNegativeFieldVals(r *RateLimitIPConfigEntry) error {
	if r.ReadRate < 0 {
		return errors.New("Read rate can not be negative")
	}
	if r.WriteRate <= 0 {
		return errors.New("Write rate can not be non-positive")
	}

	return r.ForEachCategory(func(name string, v *ReadWriteRatesConfig) error {
		if v != nil {
			if v.ReadRate < 0 {
				return errors.New(fmt.Sprintf("Read rate in %s can not be negative", name))
			}
			if v.WriteRate < 0 {
				return errors.New(fmt.Sprintf("Write rate in %s can not be negative", name))
			}
		}
		return nil
	})
}
