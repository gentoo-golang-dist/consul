//go:build consulent
// +build consulent

package fsm

import "github.com/hashicorp/consul/agent/structs"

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
