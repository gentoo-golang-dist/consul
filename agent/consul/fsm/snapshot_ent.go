package fsm

import (
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-msgpack/codec"
	"github.com/hashicorp/raft"
)

func init() {
	registerPersister(persistEnt)

	registerRestorer(structs.AreaRequestType, restoreArea)
}

func persistEnt(s *snapshot, sink raft.SnapshotSink, encoder *codec.Encoder) error {
	if err := s.persistAreas(sink, encoder); err != nil {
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

func restoreArea(header *snapshotHeader, restore *state.Restore, decoder *codec.Decoder) error {
	var req structs.Area
	if err := decoder.Decode(&req); err != nil {
		return err
	}
	if err := restore.Area(&req); err != nil {
		return err
	}
	return nil
}
