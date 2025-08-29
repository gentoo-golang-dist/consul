//go:build consulent

package structs

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/hashicorp/consul/acl"
	rateh "github.com/hashicorp/consul/agent/consul/rate"
	"golang.org/x/time/rate"
)

const (
	DefaultPartitionName = "default"
	DefaultNamespaceName = "default"
)

var OperationCategoryList = []rateh.OperationCategory{
	rateh.OperationCategoryACL,
	rateh.OperationCategoryCatalog,
	rateh.OperationCategoryConfigEntry,
	rateh.OperationCategoryConnectCA,
	rateh.OperationCategoryCoordinate,
	rateh.OperationCategoryDiscoveryChain,
	rateh.OperationCategoryServerDiscovery,
	rateh.OperationCategoryHealth,
	rateh.OperationCategoryIntention,
	rateh.OperationCategoryKV,
	rateh.OperationCategoryPreparedQuery,
	rateh.OperationCategorySession,
	rateh.OperationCategoryTxn,
	rateh.OperationCategoryAutoConfig,
	rateh.OperationCategoryFederationState,
	rateh.OperationCategoryInternal,
	rateh.OperationCategoryPeerStream,
	rateh.OperationCategoryPeering,
	rateh.OperationCategoryPartition,
	rateh.OperationCategoryDataPlane,
	rateh.OperationCategoryDNS,
	rateh.OperationCategorySubscribe,
	rateh.OperationCategoryResource,
}

type ReadWriteRatesConfig struct {
	ReadRate  rate.Limit `alias:"read_rate"`
	WriteRate rate.Limit `alias:"write_rate"`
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
	ReadRate  rate.Limit `alias:"read_rate"`
	WriteRate rate.Limit `alias:"write_rate"`

	//limits specific to a type of call
	ACL             *ReadWriteRatesConfig `json:",omitempty"` //	OperationCategoryACL             OperationCategory = "ACL"
	Catalog         *ReadWriteRatesConfig `json:",omitempty"` //   OperationCategoryCatalog         OperationCategory = "Catalog"
	ConfigEntry     *ReadWriteRatesConfig `json:",omitempty"` //   OperationCategoryConfigEntry     OperationCategory = "ConfigEntry"
	ConnectCA       *ReadWriteRatesConfig `json:",omitempty"` //   OperationCategoryConnectCA       OperationCategory = "ConnectCA"
	Coordinate      *ReadWriteRatesConfig `json:",omitempty"` //   OperationCategoryCoordinate      OperationCategory = "Coordinate"
	DiscoveryChain  *ReadWriteRatesConfig `json:",omitempty"` //   OperationCategoryDiscoveryChain  OperationCategory = "DiscoveryChain"
	ServerDiscovery *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryServerDiscovery OperationCategory = "ServerDiscovery"
	Health          *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryHealth          OperationCategory = "Health"
	Intention       *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryIntention       OperationCategory = "Intention"
	KV              *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryKV              OperationCategory = "KV"
	Tenancy         *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryPartition        OperationCategory = "Tenancy"
	PreparedQuery   *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryPreparedQuery   OperationCategory = "PreparedQuery"
	Session         *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategorySession         OperationCategory = "Session"
	Txn             *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryTxn             OperationCategory = "Txn"
	AutoConfig      *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryAutoConfig      OperationCategory = "AutoConfig"
	FederationState *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryFederationState OperationCategory = "FederationState"
	Internal        *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryInternal        OperationCategory = "Internal"
	PeerStream      *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryPeerStream      OperationCategory = "PeerStream"
	Peering         *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryPeering         OperationCategory = "Peering"
	DataPlane       *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryDataPlane       OperationCategory = "DataPlane"
	DNS             *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryDNS             OperationCategory = "DNS"
	Subscribe       *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategorySubscribe       OperationCategory = "Subscribe"
	Resource        *ReadWriteRatesConfig `json:",omitempty"` //  OperationCategoryResource        OperationCategory = "Resource"
	Hash            uint64
}

func (r *RateLimitIPConfigEntry) GetHash() uint64 {
	return r.Hash
}

func (r *RateLimitIPConfigEntry) SetHash(h uint64) {
	r.Hash = h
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
	h, err := HashConfigEntry(r)
	if err != nil {
		return err
	}
	r.Hash = h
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
	return authz.ToAllowAuthorizer().MeshReadAllowed(&authzContext)
}

func (r *RateLimitIPConfigEntry) CanWrite(authz acl.Authorizer) error {
	var authzContext acl.AuthorizerContext
	r.FillAuthzContext(&authzContext)
	return authz.ToAllowAuthorizer().MeshWriteAllowed(&authzContext)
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
