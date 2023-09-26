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
	type serviceRequest struct {
		*structs.NodeService
		Namespace string
		Partition string
	}
	type checkRequest struct {
		*structs.HealthCheck
		Namespace string
		Partition string
	}
	type NewRegReq struct {
		*structs.RegisterRequest

		// shadows the Service field from the register request so that we can detect
		// tenanted service registrations for untenanted nodes
		Service *serviceRequest

		// shadows the Check field from the register request so that we can detect
		// tenanted check registrations for untenanted nodes.
		Check *checkRequest

		// shadows the Checks field for the same reasons as the singular version.
		Checks []*checkRequest

		// Allows parsing the namespace of the whole request/node
		Namespace string

		// Allows parsing the partition of the whole request/node
		Partition string
	}
	var newReq NewRegReq
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	// checks if the node is tenanted
	if isEnterpriseData(newReq.Namespace, newReq.Partition) {
		// the whole request can be dropped because the node itself is tenanted
		return errDroppingTenantedReq
	}

	// check if the service is tenanted
	if newReq.Service != nil && !isEnterpriseData(newReq.Service.Namespace, newReq.Service.Partition) {
		// copy the shadow service pointer into the real RegisterRequest
		newReq.RegisterRequest.Service = newReq.Service.NodeService
	}

	// check if the singular check is tenanted
	if newReq.Check != nil && !isEnterpriseData(newReq.Check.Namespace, newReq.Check.Partition) {
		newReq.RegisterRequest.Check = newReq.Check.HealthCheck
	}

	// check for tenanted checks in the slice
	for _, chk := range newReq.Checks {
		if !isEnterpriseData(chk.Namespace, chk.Partition) {
			newReq.RegisterRequest.Checks = append(newReq.RegisterRequest.Checks, chk.HealthCheck)
		}
	}
	// copy the data to the output request value
	*req = *newReq.RegisterRequest
	return nil
}

func decodeDeregistrationReq(buf []byte, req *structs.DeregisterRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type NewDeRegReq struct {
		*structs.DeregisterRequest

		// Allows parsing the namespace of the whole request/node
		Namespace string

		// Allows parsing the partition of the whole request/node
		Partition string
	}
	var newReq NewDeRegReq
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	// checks if the node is tenanted
	if isEnterpriseData(newReq.Namespace, newReq.Partition) {
		// the whole request can be dropped because the node itself is tenanted
		return errDroppingTenantedReq
	}

	// copy the data to the output request value
	*req = *newReq.DeregisterRequest
	return nil
}

func decodeKVSRequest(buf []byte, req *structs.KVSRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type dirEntryReq struct {
		*structs.DirEntry
		Namespace string
		Partition string
	}
	type NewDirEntReq struct {
		*structs.KVSRequest

		// shadows the DirEnt field from  KVSRequest  so that we can detect
		// tenanted service registrations for untenanted nodes
		DirEnt *dirEntryReq
	}
	var newReq NewDirEntReq
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	if newReq.DirEnt != nil && !isEnterpriseData(newReq.DirEnt.Namespace, newReq.DirEnt.Partition) {
		return errDroppingTenantedReq
	}

	*req = *newReq.KVSRequest
	return nil
}

func decodeSessionRequest(buf []byte, req *structs.SessionRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type sessionReq struct {
		*structs.Session
		Namespace string
		Partition string
	}
	type NewSessionReq struct {
		*structs.SessionRequest

		// shadows the Session field from  SessionRequest  so that we can detect
		// tenanted service registrations for untenanted nodes
		Session *sessionReq
	}
	var newReq NewSessionReq
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	if newReq.Session != nil && !isEnterpriseData(newReq.Session.Namespace, newReq.Session.Partition) {
		return errDroppingTenantedReq

	}
	for _, sessionServiceCheck := range newReq.Session.ServiceChecks {
		if !isEnterpriseData(sessionServiceCheck.Namespace, "") {
			newReq.SessionRequest.Session.ServiceChecks = append(newReq.SessionRequest.Session.ServiceChecks, sessionServiceCheck)
		}
	}

	*req = *newReq.SessionRequest
	return nil
}

func decodePreparedQueryRequest(buf []byte, req *structs.PreparedQueryRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type serviceQuery struct {
		*structs.ServiceQuery
		Namespace string
		Partition string
	}
	type prepQuery struct {
		*structs.PreparedQuery
		Service *serviceQuery
	}
	type NewPreparedQueryReq struct {
		*structs.PreparedQueryRequest

		Query *prepQuery
	}
	var newReq NewPreparedQueryReq
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	if newReq.Query != nil && newReq.Query.Service != nil && !isEnterpriseData(newReq.Query.Service.Namespace, newReq.Query.Service.Partition) {
		return errDroppingTenantedReq
	}

	*req = *newReq.PreparedQueryRequest
	return nil
}

func decodeTxnRequest(buf []byte, req *structs.TxnRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type dirEntryReq struct {
		*structs.DirEntry
		Namespace string
		Partition string
	}
	type txnKVOp struct {
		*structs.TxnKVOp
		DirEnt *dirEntryReq
	}
	type nodeService struct {
		*structs.NodeService
		Namespace string
		Partition string
	}
	type txnServiceOp struct {
		*structs.TxnServiceOp
		Service *nodeService
	}
	type healthCheck struct {
		*structs.HealthCheck
		Namespace string
		Partition string
	}
	type txnCheckOp struct {
		*structs.TxnCheckOp
		Check *healthCheck
	}
	type session struct {
		*structs.Session
		Namespace string
		Partition string
	}
	type txnSessionOp struct {
		*structs.TxnSessionOp
		Session *session
	}
	// Only one of the types should be filled out per entry.
	type txnOp struct {
		*structs.TxnOp
		KV      *txnKVOp
		Service *txnServiceOp
		Check   *txnCheckOp
		Session *txnSessionOp
	}
	type NewTxnRequest struct {
		*structs.TxnRequest

		Ops []*txnOp
	}
	var newReq NewTxnRequest
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}
	for _, op := range newReq.Ops {
		if op.KV != nil && op.KV.DirEnt != nil && !isEnterpriseData(op.KV.DirEnt.Namespace, op.KV.DirEnt.Partition) {
			txnOp := &structs.TxnOp{
				KV: &structs.TxnKVOp{
					Verb:   op.KV.Verb,
					DirEnt: *op.KV.DirEnt.DirEntry,
				},
			}
			newReq.TxnRequest.Ops = append(newReq.TxnRequest.Ops, txnOp)
			continue
		}

		if op.Service != nil && op.Service.Service != nil && !isEnterpriseData(op.Service.Service.Namespace, op.Service.Service.Partition) {
			txnOp := &structs.TxnOp{
				Service: &structs.TxnServiceOp{
					Verb:    op.Service.Verb,
					Node:    op.Service.Node,
					Service: *op.Service.Service.NodeService,
				},
			}
			newReq.TxnRequest.Ops = append(newReq.TxnRequest.Ops, txnOp)
			continue
		}

		if op.Check != nil && op.Check.Check != nil && !isEnterpriseData(op.Check.Check.Namespace, op.Check.Check.Partition) {
			txnOp := &structs.TxnOp{
				Check: &structs.TxnCheckOp{
					Verb:  op.Check.Verb,
					Check: *op.Check.Check.HealthCheck,
				},
			}
			newReq.TxnRequest.Ops = append(newReq.TxnRequest.Ops, txnOp)
			continue
		}

		if op.Session != nil && op.Session.Session != nil && !isEnterpriseData(op.Session.Session.Namespace, op.Session.Session.Partition) {
			txnOp := &structs.TxnOp{
				Session: &structs.TxnSessionOp{
					Verb:    op.Session.Verb,
					Session: *op.Session.Session.Session,
				},
			}
			for _, sessionServiceCheck := range op.Session.Session.ServiceChecks {
				if !isEnterpriseData(sessionServiceCheck.Namespace, "") {
					txnOp.Session.Session.ServiceChecks = append(txnOp.Session.Session.ServiceChecks, sessionServiceCheck)
				}
			}
			newReq.TxnRequest.Ops = append(newReq.TxnRequest.Ops, txnOp)
		}
	}

	*req = *newReq.TxnRequest
	return nil
}

func decodeACLTokenBatchSetRequest(buf []byte, req *structs.ACLTokenBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type aclToken struct {
		*structs.ACLToken
		Namespace string
		Partition string
	}
	type NewACLTokenBatchSetRequest struct {
		*structs.ACLTokenBatchSetRequest

		Tokens []*aclToken
	}
	var newReq NewACLTokenBatchSetRequest
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	for _, token := range newReq.Tokens {
		if !isEnterpriseData(token.Namespace, token.Partition) {
			newReq.ACLTokenBatchSetRequest.Tokens = append(newReq.ACLTokenBatchSetRequest.Tokens, token.ACLToken)
		}
	}

	*req = *newReq.ACLTokenBatchSetRequest
	return nil

}

func decodeACLPolicyBatchSetRequest(buf []byte, req *structs.ACLPolicyBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type aclPolicy struct {
		*structs.ACLPolicy
		Namespace string
		Partition string
	}
	type NewACLPolicyBatchSetRequest struct {
		*structs.ACLPolicyBatchSetRequest
		Policies []*aclPolicy
	}
	var newReq NewACLPolicyBatchSetRequest
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	for _, policy := range newReq.Policies {
		if !isEnterpriseData(policy.Namespace, policy.Partition) {
			newReq.ACLPolicyBatchSetRequest.Policies = append(newReq.ACLPolicyBatchSetRequest.Policies, policy.ACLPolicy)
		}
	}

	*req = *newReq.ACLPolicyBatchSetRequest
	return nil

}

func decodeACLRoleBatchSetRequest(buf []byte, req *structs.ACLRoleBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type aclRole struct {
		*structs.ACLRole
		Namespace string
		Partition string
	}
	type NewACLRoleBatchSetRequest struct {
		*structs.ACLRoleBatchSetRequest

		Roles []*aclRole
	}
	var newReq NewACLRoleBatchSetRequest
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	for _, role := range newReq.Roles {
		if !isEnterpriseData(role.Namespace, role.Partition) {
			newReq.ACLRoleBatchSetRequest.Roles = append(newReq.ACLRoleBatchSetRequest.Roles, role.ACLRole)
		}
	}

	*req = *newReq.ACLRoleBatchSetRequest
	return nil
}

func decodeACLBindingRuleBatchSetRequest(buf []byte, req *structs.ACLBindingRuleBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type aCLBindingRule struct {
		*structs.ACLBindingRule
		Namespace string
		Partition string
	}
	type NewACLBindingRuleBatchSetRequest struct {
		*structs.ACLBindingRuleBatchSetRequest

		BindingRules []*aCLBindingRule
	}
	var newReq NewACLBindingRuleBatchSetRequest
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	for _, rule := range newReq.BindingRules {
		if !isEnterpriseData(rule.Namespace, rule.Partition) {
			newReq.ACLBindingRuleBatchSetRequest.BindingRules = append(newReq.ACLBindingRuleBatchSetRequest.BindingRules, rule.ACLBindingRule)
		}
	}

	*req = *newReq.ACLBindingRuleBatchSetRequest
	return nil
}

func decodeACLAuthMethodBatchSetRequest(buf []byte, req *structs.ACLAuthMethodBatchSetRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type aCLAuthMethod struct {
		*structs.ACLAuthMethod
		Namespace string
		Partition string
	}
	type NewACLAuthMethodBatchSetRequest struct {
		*structs.ACLAuthMethodBatchSetRequest

		AuthMethods []*aCLAuthMethod
	}
	var newReq NewACLAuthMethodBatchSetRequest
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	for _, authMethod := range newReq.AuthMethods {
		if !isEnterpriseData(authMethod.Namespace, authMethod.Partition) {
			newReq.ACLAuthMethodBatchSetRequest.AuthMethods = append(newReq.ACLAuthMethodBatchSetRequest.AuthMethods, authMethod.ACLAuthMethod)
		}
	}

	*req = *newReq.ACLAuthMethodBatchSetRequest
	return nil
}

func decodeACLAuthMethodBatchDeleteRequest(buf []byte, req *structs.ACLAuthMethodBatchDeleteRequest) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}

	type NewACLAuthMethodBatchDeleteRequest struct {
		*structs.ACLAuthMethodBatchDeleteRequest

		Namespace string
		Partition string
	}

	var newReq NewACLAuthMethodBatchDeleteRequest
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	if isEnterpriseData(newReq.Namespace, newReq.Partition) {
		return errDroppingTenantedReq
	}

	*req = *newReq.ACLAuthMethodBatchDeleteRequest
	return nil
}

func decodeServiceVirtualIP(buf []byte, req *state.ServiceVirtualIP) error {
	if !structs.OSSDowngrade {
		return structs.Decode(buf, req)
	}
	type serviceName struct {
		*structs.ServiceName
		Namespace string
		Partition string
	}
	type peeredServiceName struct {
		*structs.PeeredServiceName
		ServiceName *serviceName
	}
	type NewServiceVirtualIP struct {
		*state.ServiceVirtualIP

		Service *peeredServiceName
	}
	var newReq NewServiceVirtualIP
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	if newReq.Service != nil && newReq.Service.ServiceName != nil && !isEnterpriseData(newReq.Service.ServiceName.Namespace, newReq.Service.ServiceName.Partition) {
		return errDroppingTenantedReq

	}

	*req = *newReq.ServiceVirtualIP
	return nil
}

func decodePeeringWrite(buf []byte, req *pbpeering.PeeringWriteRequest) error {
	if !structs.OSSDowngrade {
		return structs.DecodeProto(buf, req)
	}
	if err := structs.DecodeProto(buf, req); err != nil {
		return err
	}

	if isEnterpriseData("", req.Peering.Partition) {
		return errDroppingTenantedReq
	}

	return nil
}

func decodePeeringDelete(buf []byte, req *pbpeering.PeeringDeleteRequest) error {
	if !structs.OSSDowngrade {
		return structs.DecodeProto(buf, req)
	}
	if err := structs.DecodeProto(buf, req); err != nil {
		return err
	}

	if isEnterpriseData("", req.Partition) {
		return errDroppingTenantedReq
	}

	return nil
}

func decodePeeringTrustBundleWrite(buf []byte, req *pbpeering.PeeringTrustBundleWriteRequest) error {
	if !structs.OSSDowngrade {
		return structs.DecodeProto(buf, req)
	}
	if err := structs.DecodeProto(buf, req); err != nil {
		return err
	}

	if isEnterpriseData("", req.PeeringTrustBundle.Partition) {
		return errDroppingTenantedReq
	}

	return nil
}

func decodePeeringTrustBundleDelete(buf []byte, req *pbpeering.PeeringTrustBundleDeleteRequest) error {
	if !structs.OSSDowngrade {
		return structs.DecodeProto(buf, req)
	}
	if err := structs.DecodeProto(buf, req); err != nil {
		return err
	}

	if isEnterpriseData("", req.Partition) {
		return errDroppingTenantedReq
	}

	return nil
}

func decodeConfigEntryOperation(buf []byte, req *structs.ConfigEntryRequest) error {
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
