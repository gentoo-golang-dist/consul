//go:build !consulent
// +build !consulent

package fsm

import (
	"errors"

	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpeering"
)

var (
	droppingTenantedReqErr                 = errors.New("dropping tenanted request")
	droppingPeeringWriteReqErr             = errors.New("dropping peering write request")
	droppingPeeringDeleteReqErr            = errors.New("dropping peering delete request")
	droppingPeeringTrustBundleWriteReqErr  = errors.New("dropping peering trust bundle write request")
	droppingPeeringTrustBundleDeleteReqErr = errors.New("dropping peering trust bundle delete request")
)

func isEnterpriseData(namespace, partition string) bool {
	if (namespace != "" && namespace != "default") || (partition != "" && partition != "default") {
		return true
	}
	return false
}
func decodeRegistrationReq(buf []byte, req *structs.RegisterRequest) error {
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
		return droppingTenantedReqErr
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
		return droppingTenantedReqErr
	}

	// copy the data to the output request value
	*req = *newReq.DeregisterRequest
	return nil
}

func decodeKVSRequest(buf []byte, req *structs.KVSRequest) error {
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
		newReq.KVSRequest.DirEnt = *newReq.DirEnt.DirEntry
	}

	*req = *newReq.KVSRequest
	return nil
}

func decodeSessionRequest(buf []byte, req *structs.SessionRequest) error {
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
		newReq.SessionRequest.Session = *newReq.Session.Session

	}

	*req = *newReq.SessionRequest
	return nil
}

func decodePreparedQueryRequest(buf []byte, req *structs.PreparedQueryRequest) error {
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
		newReq.PreparedQueryRequest.Query.Service = *newReq.Query.Service.ServiceQuery
	}

	*req = *newReq.PreparedQueryRequest
	return nil
}

func decodeTxnRequest(buf []byte, req *structs.TxnRequest) error {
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
			if newReq.TxnRequest != nil {
				for _, newOps := range newReq.TxnRequest.Ops {
					if newOps.KV != nil {
						newOps.KV.DirEnt = *op.KV.DirEnt.DirEntry
					}
				}
			}
		}

		if op.Service != nil && op.Service.Service != nil && !isEnterpriseData(op.Service.Service.Namespace, op.Service.Service.Partition) {
			if newReq.TxnRequest != nil {
				for _, newOps := range newReq.TxnRequest.Ops {
					if newOps.Service != nil {
						newOps.Service.Service = *op.Service.Service.NodeService
					}
				}
			}
		}

		if op.Check != nil && op.Check.Check != nil && !isEnterpriseData(op.Check.Check.Namespace, op.Check.Check.Partition) {
			if newReq.TxnRequest != nil {
				for _, newOps := range newReq.TxnRequest.Ops {
					if newOps.Check != nil {
						newOps.Check.Check = *op.Check.Check.HealthCheck
					}
				}
			}
		}

		if op.Session != nil && op.Session.Session != nil && !isEnterpriseData(op.Session.Session.Namespace, op.Session.Session.Partition) {
			if newReq.TxnRequest != nil {
				for _, newOps := range newReq.TxnRequest.Ops {
					if newOps.Session != nil {
						newOps.Session.Session = *op.Session.Session.Session
					}
				}
			}
		}
	}

	*req = *newReq.TxnRequest
	return nil
}

func decodeACLRoleBatchSetRequest(buf []byte, req *structs.ACLRoleBatchSetRequest) error {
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

func decodeServiceVirtualIP(buf []byte, req *state.ServiceVirtualIP) error {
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
		newReq.ServiceVirtualIP.Service.ServiceName = *newReq.Service.ServiceName.ServiceName

	}

	*req = *newReq.ServiceVirtualIP
	return nil
}

func decodePeeringWrite(buf []byte, req *pbpeering.PeeringWriteRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}

	if isEnterpriseData("", req.Peering.Partition) {
		return droppingPeeringWriteReqErr
	}

	return nil
}

func decodePeeringDelete(buf []byte, req *pbpeering.PeeringDeleteRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}

	if isEnterpriseData("", req.Partition) {
		return droppingPeeringDeleteReqErr
	}

	return nil
}

func decodePeeringTrustBundleWrite(buf []byte, req *pbpeering.PeeringTrustBundleWriteRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}

	if isEnterpriseData("", req.PeeringTrustBundle.Partition) {
		return droppingPeeringTrustBundleWriteReqErr
	}

	return nil
}

func decodePeeringTrustBundleDelete(buf []byte, req *pbpeering.PeeringTrustBundleDeleteRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}

	if isEnterpriseData("", req.Partition) {
		return droppingPeeringTrustBundleDeleteReqErr
	}

	return nil
}
