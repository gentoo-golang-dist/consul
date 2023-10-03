//go:build !consulent
// +build !consulent

package fsm

import (
	"errors"
	"fmt"

	"github.com/hashicorp/consul-net-rpc/go-msgpack/codec"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/proto/private/pbpeering"
)

var errDroppingTenantedReq = errors.New("dropping tenanted request")

func isEnterpriseData(namespace, partition string) bool {
	if (namespace != "" && namespace != "default") || (partition != "" && partition != "default") {
		return true
	}
	return false
}
func decodeRegistrationReq(buf []byte, req *structs.RegisterRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeRegistration(buf, req)
}

func decodeDeregistrationReq(buf []byte, req *structs.DeregisterRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeDeregistration(buf, req)
}

func decodeKVSRequest(buf []byte, req *structs.KVSRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeKVS(buf, req)
}

func decodeSessionRequest(buf []byte, req *structs.SessionRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}

	return decodeSession(buf, req)
}

func decodePreparedQueryRequest(buf []byte, req *structs.PreparedQueryRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodePreparedQuery(buf, req)
}

func decodeTxnRequest(buf []byte, req *structs.TxnRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeTxn(buf, req)
}

func decodeACLTokenBatchSetRequest(buf []byte, req *structs.ACLTokenBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeACLTokenBatchSet(buf, req)

}

func decodeACLPolicyBatchSetRequest(buf []byte, req *structs.ACLPolicyBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeACLPolicyBatchSet(buf, req)

}

func decodeACLRoleBatchSetRequest(buf []byte, req *structs.ACLRoleBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeACLRoleBatchSet(buf, req)
}

func decodeACLBindingRuleBatchSetRequest(buf []byte, req *structs.ACLBindingRuleBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeACLBindingRuleBatchSet(buf, req)
}

func decodeACLAuthMethodBatchSetRequest(buf []byte, req *structs.ACLAuthMethodBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeACLAuthMethodBatchSet(buf, req)
}

func decodeACLAuthMethodBatchDeleteRequest(buf []byte, req *structs.ACLAuthMethodBatchDeleteRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}

	return decodeACLAuthMethodBatchDelete(buf, req)
}

func decodeServiceVirtualIPRequest(buf []byte, req *state.ServiceVirtualIP) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	return decodeServiceVirtualIP(buf, req)
}

func decodePeeringWriteRequest(buf []byte, req *pbpeering.PeeringWriteRequest) error {
	if !structs.OSSDowngrade {
		return structs.DecodeProto(buf, req)
	}
	return decodePeeringWrite(buf, req)
}

func decodePeeringDeleteRequest(buf []byte, req *pbpeering.PeeringDeleteRequest) error {
	if !structs.OSSDowngrade {
		return structs.DecodeProto(buf, req)
	}

	return decodePeeringDelete(buf, req)
}

func decodePeeringTrustBundleWriteRequest(buf []byte, req *pbpeering.PeeringTrustBundleWriteRequest) error {
	if !structs.OSSDowngrade {
		return structs.DecodeProto(buf, req)
	}
	return decodePeeringTrustBundleWrite(buf, req)
}

func decodePeeringTrustBundleDeleteRequest(buf []byte, req *pbpeering.PeeringTrustBundleDeleteRequest) error {
	if !structs.OSSDowngrade {
		return structs.DecodeProto(buf, req)
	}
	return decodePeeringTrustBundleDelete(buf, req)
}

func decodeConfigEntryOperationRequest(buf []byte, req *structs.ConfigEntryRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}

	newReq := &ShadowConfigEntryRequest{
		ConfigEntryRequest: req,
	}
	if err := structs.Decode(buf, newReq); err != nil {
		return err
	}
	shadowConfigEntry := newReq.ConfigEntryRequest.Entry.(ShadowConfigentry)
	if shadowConfigEntry.CheckEnt() {
		return errDroppingTenantedReq
	}
	req.Entry = shadowConfigEntry.GetRealConfigEntry()
	return nil
}

type ShadowConfigEntryRequest struct {
	*structs.ConfigEntryRequest
}

func (c *ShadowConfigEntryRequest) UnmarshalBinary(data []byte) error {
	// First decode the kind prefix
	var kind string
	dec := codec.NewDecoderBytes(data, structs.MsgpackHandle)
	if err := dec.Decode(&kind); err != nil {
		return err
	}

	// Then decode the real thing with appropriate kind of ConfigEntry
	entry, err := MakeShadowConfigEntry(kind, "")
	if err != nil {
		return err
	}
	c.Entry = entry
	// Alias juggling to prevent infinite recursive calls back to this decode
	// method.
	type Alias structs.ConfigEntryRequest
	as := struct {
		*Alias
	}{
		Alias: (*Alias)(c.ConfigEntryRequest),
	}
	if err := dec.Decode(&as); err != nil {
		return err
	}
	return nil
}
func MakeShadowConfigEntry(kind, name string) (structs.ConfigEntry, error) {
	switch kind {
	case structs.RateLimitIPConfig:
		return nil, errDroppingTenantedReq
	case structs.ServiceDefaults:
		return &ShadowServiceConfigEntry{ServiceConfigEntry: &structs.ServiceConfigEntry{Name: name}}, nil
	case structs.ProxyDefaults:
		return &ShadowProxyConfigEntry{ProxyConfigEntry: &structs.ProxyConfigEntry{Name: name}}, nil
	case structs.ServiceRouter:
		return &ShadowServiceRouterConfigEntry{ServiceRouterConfigEntry: &structs.ServiceRouterConfigEntry{Name: name}}, nil
	case structs.ServiceSplitter:
		return &ShadowServiceSplitterConfigEntry{ServiceSplitterConfigEntry: &structs.ServiceSplitterConfigEntry{Name: name}}, nil
	case structs.ServiceResolver:
		return &ShadowServiceResolverConfigEntry{ServiceResolverConfigEntry: &structs.ServiceResolverConfigEntry{Name: name}}, nil
	case structs.IngressGateway:
		return &ShadowIngressGatewayConfigEntry{IngressGatewayConfigEntry: &structs.IngressGatewayConfigEntry{Name: name}}, nil
	case structs.TerminatingGateway:
		return &ShadowTerminatingGatewayConfigEntry{TerminatingGatewayConfigEntry: &structs.TerminatingGatewayConfigEntry{Name: name}}, nil
	case structs.ServiceIntentions:
		return &ShadowServiceIntentionsConfigEntry{ServiceIntentionsConfigEntry: &structs.ServiceIntentionsConfigEntry{Name: name}}, nil
	case structs.MeshConfig:
		return &ShadowMeshConfigEntry{MeshConfigEntry: &structs.MeshConfigEntry{}}, nil
	case structs.ExportedServices:
		return &ShadowExportedServicesConfigEntry{ExportedServicesConfigEntry: &structs.ExportedServicesConfigEntry{Name: name}}, nil
	case structs.SamenessGroup:
		return &ShadowSamenessGroupConfigEntry{SamenessGroupConfigEntry: &structs.SamenessGroupConfigEntry{Name: name}}, nil
	case structs.APIGateway:
		return &ShadowAPIGatewayConfigEntry{APIGatewayConfigEntry: &structs.APIGatewayConfigEntry{Name: name}}, nil
	case structs.BoundAPIGateway:
		return &ShadowBoundAPIGatewayConfigEntry{BoundAPIGatewayConfigEntry: &structs.BoundAPIGatewayConfigEntry{Name: name}}, nil
	case structs.InlineCertificate:
		return &ShadowInlineCertificateConfigEntry{InlineCertificateConfigEntry: &structs.InlineCertificateConfigEntry{Name: name}}, nil
	case structs.HTTPRoute:
		return &ShadowHTTPRouteConfigEntry{HTTPRouteConfigEntry: &structs.HTTPRouteConfigEntry{Name: name}}, nil
	case structs.TCPRoute:
		return &ShadowTCPRouteConfigEntry{TCPRouteConfigEntry: &structs.TCPRouteConfigEntry{Name: name}}, nil
	case structs.JWTProvider:
		return &ShadowJWTProviderConfigEntry{JWTProviderConfigEntry: &structs.JWTProviderConfigEntry{Name: name}}, nil
	default:
		return nil, fmt.Errorf("invalid config entry kind: %s", kind)
	}
}

type ShadowBase struct {
	Namespace string
	Partition string
}

func (s ShadowBase) CheckEnt() bool {

	return isEnterpriseData(s.Namespace, s.Partition)
}

type ShadowConfigentry interface {
	CheckEnt() bool
	GetRealConfigEntry() structs.ConfigEntry
}

type ShadowProxyConfigEntry struct {
	*structs.ProxyConfigEntry
	ShadowBase
}

func (s ShadowProxyConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.ProxyConfigEntry
}

type ShadowServiceResolverConfigEntry struct {
	*structs.ServiceResolverConfigEntry
	ShadowBase
}

func (s ShadowServiceResolverConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.ServiceResolverConfigEntry
}

func (e *ShadowProxyConfigEntry) UnmarshalBinary(data []byte) error {
	// The goal here is to add a post-decoding operation to
	// decoding of a ProxyConfigEntry. The cleanest way I could
	// find to do so was to implement the BinaryMarshaller interface
	// and use a type alias to do the original round of decoding,
	// followed by a MapWalk of the Config to coerce everything
	// into JSON compatible types.
	type Alias structs.ProxyConfigEntry
	as := struct {
		*Alias
		*ShadowBase
	}{
		Alias:      (*Alias)(e.ProxyConfigEntry),
		ShadowBase: &e.ShadowBase,
	}
	dec := codec.NewDecoderBytes(data, structs.MsgpackHandle)
	if err := dec.Decode(&as); err != nil {
		return err
	}
	config, err := lib.MapWalk(e.Config)
	if err != nil {
		return err
	}
	e.Config = config
	return nil
}

type ShadowServiceConfigEntry struct {
	*structs.ServiceConfigEntry
	ShadowBase
}

func (s ShadowServiceConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.ServiceConfigEntry
}

type ShadowServiceRouterConfigEntry struct {
	*structs.ServiceRouterConfigEntry
	ShadowBase
}

func (s ShadowServiceRouterConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.ServiceRouterConfigEntry
}

type ShadowServiceSplitterConfigEntry struct {
	*structs.ServiceSplitterConfigEntry
	ShadowBase
}

func (s ShadowServiceSplitterConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.ServiceSplitterConfigEntry
}

type ShadowIngressGatewayConfigEntry struct {
	*structs.IngressGatewayConfigEntry
	ShadowBase
}

func (s ShadowIngressGatewayConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.IngressGatewayConfigEntry
}

type ShadowTerminatingGatewayConfigEntry struct {
	*structs.TerminatingGatewayConfigEntry
	ShadowBase
}

func (s ShadowTerminatingGatewayConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.TerminatingGatewayConfigEntry
}

type ShadowServiceIntentionsConfigEntry struct {
	*structs.ServiceIntentionsConfigEntry
	ShadowBase
}

func (s ShadowServiceIntentionsConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.ServiceIntentionsConfigEntry
}

type ShadowMeshConfigEntry struct {
	*structs.MeshConfigEntry
	ShadowBase
}

func (s ShadowMeshConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.MeshConfigEntry
}

type ShadowExportedServicesConfigEntry struct {
	*structs.ExportedServicesConfigEntry
	ShadowBase
}

func (s ShadowExportedServicesConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.ExportedServicesConfigEntry
}

type ShadowSamenessGroupConfigEntry struct {
	*structs.SamenessGroupConfigEntry
	ShadowBase
}

func (s ShadowSamenessGroupConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.SamenessGroupConfigEntry
}

type ShadowAPIGatewayConfigEntry struct {
	*structs.APIGatewayConfigEntry
	ShadowBase
}

func (s ShadowAPIGatewayConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.APIGatewayConfigEntry
}

type ShadowBoundAPIGatewayConfigEntry struct {
	*structs.BoundAPIGatewayConfigEntry
	ShadowBase
}

func (s ShadowBoundAPIGatewayConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.BoundAPIGatewayConfigEntry
}

type ShadowInlineCertificateConfigEntry struct {
	*structs.InlineCertificateConfigEntry
	ShadowBase
}

func (s ShadowInlineCertificateConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.InlineCertificateConfigEntry
}

type ShadowHTTPRouteConfigEntry struct {
	*structs.HTTPRouteConfigEntry
	ShadowBase
}

func (s ShadowHTTPRouteConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.HTTPRouteConfigEntry
}

type ShadowTCPRouteConfigEntry struct {
	*structs.TCPRouteConfigEntry
	ShadowBase
}

func (s ShadowTCPRouteConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.TCPRouteConfigEntry
}

type ShadowJWTProviderConfigEntry struct {
	*structs.JWTProviderConfigEntry
	ShadowBase
}

func (s ShadowJWTProviderConfigEntry) GetRealConfigEntry() structs.ConfigEntry {
	return s.JWTProviderConfigEntry
}
