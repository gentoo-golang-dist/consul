// +build consulent

package fsm

import (
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
	"github.com/hashicorp/consul/proto/pbpartition"
	"github.com/hashicorp/go-msgpack/codec"
	"github.com/hashicorp/raft"
)

func init() {
	registerPersister(persistEnt)
	registerRestorer(structs.AreaRequestType, restoreArea)
	registerRestorer(structs.LicenseRequestType, restoreLicense)
	registerRestorer(structs.NamespaceWriteRequestType, restoreNamespace)
	registerRestorer(structs.NamespaceDeletionStatusRequestType, restoreNamespaceDeletion)
	registerRestorer(structs.PartitionWriteRequestType, restorePartition)
}

func persistEnt(s *snapshot, sink raft.SnapshotSink, encoder *codec.Encoder) error {
	if err := s.persistAreas(sink, encoder); err != nil {
		return err
	}

	if err := s.persistLicense(sink, encoder); err != nil {
		return err
	}

	if err := s.persistNamespaces(sink, encoder); err != nil {
		return err
	}

	if err := s.persistPartitions(sink, encoder); err != nil {
		return err
	}
	return nil
}

func (s *snapshot) persistAreas(sink raft.SnapshotSink, encoder *codec.Encoder) error {
	areas, err := s.state.Areas()
	if err != nil {
		return err
	}

	for area := areas.Next(); area != nil; area = areas.Next() {
		sink.Write([]byte{byte(structs.AreaRequestType)})
		if err := encoder.Encode(area); err != nil {
			return err
		}
	}
	return nil
}

func restoreArea(header *SnapshotHeader, restore *state.Restore, decoder *codec.Decoder) error {
	var req structs.Area
	if err := decoder.Decode(&req); err != nil {
		return err
	}
	if err := restore.Area(&req); err != nil {
		return err
	}
	return nil
}

func (s *snapshot) persistLicense(sink raft.SnapshotSink, encoder *codec.Encoder) error {
	lic, err := s.state.License()
	if err != nil {
		return err
	}

	if lic != nil {
		if _, err := sink.Write([]byte{byte(structs.LicenseRequestType)}); err != nil {
			return err
		}
		if err := encoder.Encode(lic); err != nil {
			return err
		}
	}

	return nil
}

func restoreLicense(header *SnapshotHeader, restore *state.Restore, decoder *codec.Decoder) error {
	var req structs.StoredLicense
	if err := decoder.Decode(&req); err != nil {
		return err
	}

	if err := restore.License(&req); err != nil {
		return err
	}

	return nil
}

func (s *snapshot) persistNamespaces(sink raft.SnapshotSink, encoder *codec.Encoder) error {
	namespaces, err := s.state.Namespaces()
	if err != nil {
		return err
	}

	for ns := namespaces.Next(); ns != nil; ns = namespaces.Next() {
		sink.Write([]byte{byte(structs.NamespaceWriteRequestType)})
		// here we are relying on the BinaryMarhaler interface to protobuf encode the contents.
		if err := encoder.Encode(ns); err != nil {
			return err
		}
	}

	statuses, err := s.state.NamespaceDeletionStatuses()
	if err != nil {
		return err
	}

	for status := statuses.Next(); status != nil; status = statuses.Next() {
		sink.Write([]byte{byte(structs.NamespaceDeletionStatusRequestType)})
		// here we are relying on the BinaryMarshaler interface to protobuf encode the contents
		if err := encoder.Encode(status); err != nil {
			return err
		}
	}
	return nil
}

func restoreNamespace(header *SnapshotHeader, restore *state.Restore, decoder *codec.Decoder) error {
	var ns pbnamespace.Namespace

	if err := decoder.Decode(&ns); err != nil {
		return err
	}
	if err := restore.Namespace(&ns); err != nil {
		return err
	}

	return nil
}

func restoreNamespaceDeletion(header *SnapshotHeader, restore *state.Restore, decoder *codec.Decoder) error {
	var status pbnamespace.NamespaceDeletionStatus

	if err := decoder.Decode(&status); err != nil {
		return err
	}
	if err := restore.NamespaceDeletionStatus(&status); err != nil {
		return err
	}
	return nil
}

func (s *snapshot) persistPartitions(sink raft.SnapshotSink, encoder *codec.Encoder) error {
	partitions, err := s.state.Partitions()
	if err != nil {
		return err
	}

	for t := partitions.Next(); t != nil; t = partitions.Next() {
		sink.Write([]byte{byte(structs.PartitionWriteRequestType)})
		// here we are relying on the BinaryMarhaler interface to protobuf encode the contents.
		if err := encoder.Encode(t); err != nil {
			return err
		}
	}

	return nil
}

func restorePartition(_ *SnapshotHeader, restore *state.Restore, decoder *codec.Decoder) error {
	var t pbpartition.AdminPartition

	if err := decoder.Decode(&t); err != nil {
		return err
	}
	if err := restore.Partition(&t); err != nil {
		return err
	}

	return nil
}
