//go:build consulent

package types

import (
	"errors"

	"github.com/hashicorp/consul/internal/resource"
	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
)

var v validator = &enterpriseActionValidator{}

type enterpriseActionValidator struct{}

func (e *enterpriseActionValidator) ValidateAction(data interface{ GetAction() pbauth.Action }) error {
	// enumcover:pbauth.Action
	switch data.GetAction() {
	case pbauth.Action_ACTION_ALLOW:
	case pbauth.Action_ACTION_DENY:
	case pbauth.Action_ACTION_UNSPECIFIED:
		fallthrough
	default:
		return resource.ErrInvalidField{
			Name:    "data.action",
			Wrapped: errors.New("action must be either allow or deny"),
		}
	}
	return nil
}

var _ validator = (*enterpriseActionValidator)(nil)
