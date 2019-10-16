// +build consulent

package acl

import "github.com/hashicorp/consul/sentinel"

// EnterpriseACLConfig stub
type EnterpriseACLConfig struct {
	Sentinel sentinel.Evaluator
}
