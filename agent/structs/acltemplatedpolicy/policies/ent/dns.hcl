
partition "default" {
	namespace "default" {
		query_prefix "" {
			policy = "read"
		}
	}
}

partition_prefix "" {
	namespace_prefix "" {
		node_prefix "" {
			policy = "read"
		}
		service_prefix "" {
			policy = "read"
		}
	}
}