//go:build consulent
// +build consulent

package controller

import (
	"context"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/agent/consul/controller"
	"github.com/hashicorp/consul/agent/consul/fsm"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/consul/agent/structs"
)

type rateLimiterReconciler struct {
	fsm        *fsm.FSM
	logger     hclog.Logger
	controller controller.Controller
}

func (r rateLimiterReconciler) Reconcile(ctx context.Context, req controller.Request) error {
	switch req.Kind {
	case structs.RateLimitIPConfig:
		return reconcileEntry(r.fsm.State(), requestLogger(r.logger, req), ctx, req)
	default:
		return nil
	}
}

func reconcileEntry(store *state.Store, logger hclog.Logger, ctx context.Context, req controller.Request) error {
	_, entry, err := store.ConfigEntry(nil, req.Kind, req.Name, req.Meta)
	if err != nil {
		logger.Warn("error fetching config entry for reconciliation request", "error", err)
		return err
	}

	// Entry is deleted
	if entry == nil {
		//TODO (ip-ratelimit): update rate-limiter config
		return nil
	}

	// Entry is updated
	switch entry.(type) {
	case *structs.RateLimitIPConfigEntry:
		//TODO (ip-ratelimit): update rate-limiter config
	}
	return nil
}

// NewRateLimiterController initializes a controller that reconciles rate limiter config
func NewRateLimiterController(fsm *fsm.FSM, publisher state.EventPublisher, logger hclog.Logger) controller.Controller {
	reconciler := &rateLimiterReconciler{
		fsm:    fsm,
		logger: logger,
	}
	reconciler.controller = controller.New(publisher, reconciler)
	return reconciler.controller.Subscribe(
		&stream.SubscribeRequest{
			Topic:   state.EventTopicIPRateLimit,
			Subject: stream.SubjectWildcard,
		},
	)
}

// requestLogger returns a logger that adds some request-specific fields to the given logger
func requestLogger(logger hclog.Logger, request controller.Request) hclog.Logger {
	meta := request.Meta
	return logger.With("kind", request.Kind, "name", request.Name, "namespace", meta.NamespaceOrDefault(), "partition", meta.PartitionOrDefault())
}
