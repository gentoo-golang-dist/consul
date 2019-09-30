// +build consulent

package agentpb

const (
	NamespaceDefaultName string = "default"
)

/*
   Until we move to gRPC we still have to support the old net/rpc infrastructure.
   That old infrastructure is using msgpackrpc to send the data over the wire. However
   we do not want our protobuf defined structures to be msgpack encoded. Fortunately
   the msgpack encoder checks if the type being encoded implements the BinaryMarshaller
   and BinaryUnmarshaller interfaces and will use those functions. Therefore for all
   of our requests and responses that will go through the net/rpc infrastructure we
   must implement these interfaces. It would be amazing if gogo could generate them
   for us but until that point in time we just need to write these ourselves.
*/

func (r *NamespaceWriteRequest) MarshalBinary() ([]byte, error) {
	return r.Marshal()
}

func (r *NamespaceWriteRequest) UnmarshalBinary(data []byte) error {
	return r.Unmarshal(data)
}

func (r *NamespaceReadRequest) MarshalBinary() ([]byte, error) {
	return r.Marshal()
}

func (r *NamespaceReadRequest) UnmarshalBinary(data []byte) error {
	return r.Unmarshal(data)
}

func (r *NamespaceDeleteRequest) MarshalBinary() ([]byte, error) {
	return r.Marshal()
}

func (r *NamespaceDeleteRequest) UnmarshalBinary(data []byte) error {
	return r.Unmarshal(data)
}

func (r *NamespaceListRequest) MarshalBinary() ([]byte, error) {
	return r.Marshal()
}

func (r *NamespaceListRequest) UnmarshalBinary(data []byte) error {
	return r.Unmarshal(data)
}

func (r *NamespaceResponse) MarshalBinary() ([]byte, error) {
	return r.Marshal()
}

func (r *NamespaceResponse) UnmarshalBinary(data []byte) error {
	return r.Unmarshal(data)
}

func (r *NamespacesResponse) MarshalBinary() ([]byte, error) {
	return r.Marshal()
}

func (r *NamespacesResponse) UnmarshalBinary(data []byte) error {
	return r.Unmarshal(data)
}

func (r *NamespaceRaftWriteRequest) MarshalBinary() ([]byte, error) {
	return r.Marshal()
}

func (r *NamespaceRaftWriteRequest) UnmarshalBinary(data []byte) error {
	return r.Unmarshal(data)
}

func (r *NamespaceRaftDeleteRequest) MarshalBinary() ([]byte, error) {
	return r.Marshal()
}

func (r *NamespaceRaftDeleteRequest) UnmarshalBinary(data []byte) error {
	return r.Unmarshal(data)
}
