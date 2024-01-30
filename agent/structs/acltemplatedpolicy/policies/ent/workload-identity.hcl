partition "{{.Partition}}" {
	namespace "{{.Namespace}}" {
		identity "{{.Name}}" {
			policy = "write"
		}
	}
}