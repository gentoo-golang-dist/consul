
partition "{{.Partition}}" {
	namespace "default" {
		node "{{.Name}}" {
			policy = "write"
		}
	}

	namespace_prefix "" {
		service_prefix "" {
			policy = "read"
		}
	}
}