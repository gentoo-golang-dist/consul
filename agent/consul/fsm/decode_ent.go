//go:build consulent
// +build consulent

package fsm

import (
	"errors"

	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/private/pbpeering"
)

func isEnterpriseData(namespace, partition string) bool {
	if (namespace != "" && namespace != "default") || (partition != "" && partition != "default") {
		return true
	}
	return false
}

var errDroppingTenantedReq = errors.New("dropping tenanted request")

func decodeRegistrationReq(buf []byte, req *structs.RegisterRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeDeregistrationReq(buf []byte, req *structs.DeregisterRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeKVSRequest(buf []byte, req *structs.KVSRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeSessionRequest(buf []byte, req *structs.SessionRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodePreparedQueryRequest(buf []byte, req *structs.PreparedQueryRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeTxnRequest(buf []byte, req *structs.TxnRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeACLTokenBatchSetRequest(buf []byte, req *structs.ACLTokenBatchSetRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeACLPolicyBatchSetRequest(buf []byte, req *structs.ACLPolicyBatchSetRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeACLRoleBatchSetRequest(buf []byte, req *structs.ACLRoleBatchSetRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeACLBindingRuleBatchSetRequest(buf []byte, req *structs.ACLBindingRuleBatchSetRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeACLAuthMethodBatchSetRequest(buf []byte, req *structs.ACLAuthMethodBatchSetRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeACLAuthMethodBatchDeleteRequest(buf []byte, req *structs.ACLAuthMethodBatchDeleteRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeServiceVirtualIPRequest(buf []byte, req *state.ServiceVirtualIP) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}

func decodePeeringWriteRequest(buf []byte, req *pbpeering.PeeringWriteRequest) error {
	if err := structs.DecodeProto(buf, req); err != nil {
		return err
	}
	return nil
}

func decodePeeringDeleteRequest(buf []byte, req *pbpeering.PeeringDeleteRequest) error {
	if err := structs.DecodeProto(buf, req); err != nil {
		return err
	}
	return nil
}

func decodePeeringTrustBundleWriteRequest(buf []byte, req *pbpeering.PeeringTrustBundleWriteRequest) error {
	if err := structs.DecodeProto(buf, req); err != nil {
		return err
	}
	return nil
}

func decodePeeringTrustBundleDeleteRequest(buf []byte, req *pbpeering.PeeringTrustBundleDeleteRequest) error {
	if err := structs.DecodeProto(buf, req); err != nil {
		return err
	}
	return nil
}

func decodeConfigEntryOperationRequest(buf []byte, req *structs.ConfigEntryRequest) error {
	if err := structs.Decode(buf, req); err != nil {
		return err
	}
	return nil
}
