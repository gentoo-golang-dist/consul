//go:build consulent

package controller

import (
	"context"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/multilimiter"
	"github.com/hashicorp/consul/agent/consul/rate"
	"github.com/hashicorp/consul/agent/consul/stream"
	trate "golang.org/x/time/rate"

	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/agent/consul/controller"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/structs"
)

//go:generate mockery --tags consulent --name readEntryFunc --inpackage --filename mock_readEntry.go
type readEntryFunc func(k string, n string, m *acl.EnterpriseMeta) (uint64, structs.ConfigEntry, error)

//go:generate mockery --tags consulent --name updater --inpackage --filename mock_updater.go
type updater interface {
	UpdateIPConfig(cfg rate.IPLimitConfig)
}

const requestLimitsBurstMultiplier = 10

func limiterConfig(rate trate.Limit) multilimiter.LimiterConfig {
	return multilimiter.LimiterConfig{
		Rate:  rate,
		Burst: int(rate) * requestLimitsBurstMultiplier,
	}
}

type rateLimiterReconciler struct {
	readEntry  func(k string, n string, m *acl.EnterpriseMeta) (uint64, structs.ConfigEntry, error)
	logger     hclog.Logger
	controller controller.Controller
	updater    updater
}

func (r rateLimiterReconciler) Reconcile(ctx context.Context, req controller.Request) error {
	switch req.Kind {
	case structs.RateLimitIPConfig:
		return reconcileEntry(r.readEntry, requestLogger(r.logger, req), ctx, req, r.updater)
	default:
		return nil
	}
}

func reconcileEntry(readEntry readEntryFunc, logger hclog.Logger, _ context.Context, req controller.Request, updater updater) error {
	_, entry, err := readEntry(req.Kind, req.Name, req.Meta)
	if err != nil {
		logger.Warn("error fetching config entry for reconciliation request", "error", err)
		return err
	}

	// Entry is deleted, pass an empty struct to clear all the limiter configs
	if entry == nil {
		updater.UpdateIPConfig(rate.IPLimitConfig{})
		return nil
	}

	// Entry is updated, apply the new config
	switch entry.(type) {
	case *structs.RateLimitIPConfigEntry:
		config := configEntryToIPLimitConfig(entry.(*structs.RateLimitIPConfigEntry))
		updater.UpdateIPConfig(config)
	}
	return nil
}

func configEntryToIPLimitConfig(entry *structs.RateLimitIPConfigEntry) rate.IPLimitConfig {
	// This should never happen but just to be safe.
	if entry == nil {
		return rate.IPLimitConfig{}
	}
	ic := rate.IPLimitConfig{
		Mode: rate.ModeFromName[entry.Mode],
		GlobalConfig: rate.ReadWriteConfig{
			ReadConfig:  limiterConfig(entry.ReadRate),
			WriteConfig: limiterConfig(entry.WriteRate),
		},
	}

	_ = entry.ForEachCategory(func(name string, v *structs.ReadWriteRatesConfig) error {
		cfg := rate.ReadWriteConfig{
			ReadConfig:  multilimiter.LimiterConfig{Rate: trate.Inf},
			WriteConfig: multilimiter.LimiterConfig{Rate: trate.Inf},
		}
		if v != nil {
			if ic.PerCategoryConfig == nil {
				ic.PerCategoryConfig = make(map[rate.OperationCategory]rate.ReadWriteConfig)
			}
			cfg.ReadConfig = limiterConfig(v.ReadRate)
			cfg.WriteConfig = limiterConfig(v.WriteRate)
			ic.PerCategoryConfig[rate.OperationCategory(name)] = cfg
		}
		return nil
	})
	return ic
}

// NewRateLimiterController initializes a controller that reconciles rate limiter config
func NewRateLimiterController(readEntry readEntryFunc, publisher state.EventPublisher, logger hclog.Logger, updater updater) controller.Controller {
	reconciler := &rateLimiterReconciler{
		readEntry: readEntry,
		logger:    logger,
		updater:   updater,
	}
	reconciler.controller = controller.New(publisher, reconciler).
		WithLogger(logger.With("controller", "rateLimiterController"))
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
