//go:build consulent
// +build consulent

package fsm

import (
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
)

const droppingTenantedReq = "dropping tenanted request"

func decodeRegistrationReq(buf []byte, req *structs.RegisterRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodeDeregistrationReq(buf []byte, req *structs.DeregisterRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodeKVSRequest(buf []byte, req *structs.KVSRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodeSessionRequest(buf []byte, req *structs.SessionRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodePreparedQueryRequest(buf []byte, req *structs.PreparedQueryRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodeTxnRequest(buf []byte, req *structs.TxnRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodeACLRoleBatchSetRequest(buf []byte, req *structs.ACLRoleBatchSetRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodeACLBindingRuleBatchSetRequest(buf []byte, req *structs.ACLBindingRuleBatchSetRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodeACLAuthMethodBatchSetRequest(buf []byte, req *structs.ACLAuthMethodBatchSetRequest) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}

func decodeServiceVirtualIP(buf []byte, req *state.ServiceVirtualIP) error {
	if err := structs.Decode(buf, &req); err != nil {
		return err
	}
	return nil
}
