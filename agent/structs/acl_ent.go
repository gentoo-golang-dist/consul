// +build consulent

package structs

const (
	EnterpriseACLPolicyGlobalManagement = `
namespace_prefix "" {
	acl = "write"
	key_prefix "" {
		policy = "write"
	}
	node_prefix "" {
		# node policy is restricted to read within a namespace
		policy = "read"
	}
	session_prefix "" {
		policy = "write"
	}
	service_prefix "" {
		policy = "write"
	}
}
`
)
