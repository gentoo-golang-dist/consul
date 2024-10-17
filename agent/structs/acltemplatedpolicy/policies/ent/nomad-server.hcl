
partition "{{.Partition}}" {
  agent_prefix "" {
    policy = "read"
  }
  namespace "{{.Namespace}}" {
    acl = "write"
    node_prefix "" {
    policy = "read"
    }
    service_prefix "" {
    policy = "write"
    }
  }
}