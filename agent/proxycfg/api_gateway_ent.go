//go:build consulent
// +build consulent

package proxycfg

import (
	"context"
)

func watchJWTProviders(ctx context.Context, h *handlerAPIGateway) error {
	return nil
}

func setJWTProvider(u UpdateEvent, snap *ConfigSnapshot) error {
	return nil
}
