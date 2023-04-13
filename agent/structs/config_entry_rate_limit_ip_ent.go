//go:build consulent
// +build consulent

package structs

import (
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/consul/acl"
	"golang.org/x/time/rate"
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
	OperationCategoryStatus          OperationCategory = "Status"
	OperationCategoryTxn             OperationCategory = "Txn"
	OperationCategoryAutoConfig      OperationCategory = "AutoConfig"
	OperationCategoryFederationState OperationCategory = "FederationState"
	OperationCategoryInternal        OperationCategory = "Internal"
	OperationCategoryOperator        OperationCategory = "Operator"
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
	OperationCategoryStatus,
	OperationCategoryTxn,
	OperationCategoryAutoConfig,
	OperationCategoryFederationState,
	OperationCategoryInternal,
	OperationCategoryOperator,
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
	PerCategoryLimits map[OperationCategory]*ReadWriteRatesConfig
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
	m := make(map[OperationCategory]*ReadWriteRatesConfig)
	for k, v := range r.PerCategoryLimits {
		for _, o := range OperationCategoryList {
			if strings.EqualFold(string(o), string(k)) {
				m[o] = v
				break
			}
		}
	}
	if len(m) != len(r.PerCategoryLimits) {
		return fmt.Errorf("invalid IP rate limiter category")
	}
	r.PerCategoryLimits = m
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

	for c, v := range r.PerCategoryLimits {
		if v != nil {
			if v.ReadRate < 0 {
				return errors.New(fmt.Sprintf("Read rate in %s can not be negative", c))
			}
			if v.WriteRate < 0 {
				return errors.New(fmt.Sprintf("Write rate in %s can not be negative", c))
			}
		}
	}

	return nil
}
