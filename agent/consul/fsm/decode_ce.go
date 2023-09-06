//go:build !consulent
// +build !consulent

package fsm

import (
	"errors"

	"github.com/hashicorp/consul/agent/structs"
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
		return errors.New("dropping enterprise req")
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
	type NewRegReq struct {
		*structs.DeregisterRequest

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
		return errors.New("dropping enterprise req")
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

		// Allows parsing the namespace of the whole request/node
		Namespace string

		// Allows parsing the partition of the whole request/node
		Partition string
	}
	var newReq NewDirEntReq
	if err := structs.Decode(buf, &newReq); err != nil {
		return err
	}

	// checks if the node is tenanted
	if isEnterpriseData(newReq.Namespace, newReq.Partition) {
		// the whole request can be dropped because the node itself is tenanted
		return errors.New("dropping enterprise req")
	}

	if newReq.DirEnt != nil && !isEnterpriseData(newReq.DirEnt.Namespace, newReq.DirEnt.Partition) {
		newReq.KVSRequest.DirEnt = *newReq.DirEnt.DirEntry
	}

	*req = *newReq.KVSRequest
	return nil
}
