agent_prefix "" {
  policy = "read"
}
namespace "{{.Namespace}}" {
  node_prefix "" {
    policy = "read"
  }
  service_prefix "" {
    policy = "write"
  }
  key_prefix "" {
    policy = "read"
  }
}