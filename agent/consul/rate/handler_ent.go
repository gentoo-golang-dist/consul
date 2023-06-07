//go:build consulent
// +build consulent

package rate

import (
	"fmt"
	"github.com/hashicorp/consul/agent/consul/multilimiter"
	"github.com/hashicorp/consul/agent/metadata"
	"reflect"
)

type IPLimitConfig struct {
	Mode Mode
	// GlobalConfig  configures the global rate limiter for read/write operations.
	GlobalConfig ReadWriteConfig

	PerCategoryConfig map[OperationCategory]ReadWriteConfig
}

const (
	IPRateLimiterReadDescLable  = "ip/read"
	IPRateLimiterWriteDescLable = "ip/write"
)

func (h *Handler) UpdateIPConfig(cfg IPLimitConfig) {
	existingCfg := h.ipCfg.Load()
	h.ipCfg.Store(&cfg)
	h.reconcileIPConfig(cfg, existingCfg)
}

func (h *Handler) reconcileIPConfig(cfg IPLimitConfig, existing *IPLimitConfig) {

	if reflect.DeepEqual(existing, &cfg) {
		h.logger.Warn("UpdateConfig called but configuration has not changed.  Skipping updating the server rate limiter configuration.")
		return
	}
	if isInfRate(cfg.GlobalConfig.WriteConfig) || cfg.Mode == ModeDisabled {
		h.limiter.DeleteConfig(globalIPWrite)
	} else {
		if existing == nil || !reflect.DeepEqual(existing.GlobalConfig.WriteConfig, cfg.GlobalConfig.WriteConfig) || (existing.Mode != cfg.Mode && cfg.Mode != ModeDisabled) {
			h.limiter.UpdateConfig(cfg.GlobalConfig.WriteConfig, globalIPWrite)
		}
	}
	if isInfRate(cfg.GlobalConfig.ReadConfig) || cfg.Mode == ModeDisabled {
		h.limiter.DeleteConfig(globalIPRead)
	} else {
		if existing == nil || !reflect.DeepEqual(existing.GlobalConfig.ReadConfig, cfg.GlobalConfig.ReadConfig) || (existing.Mode != cfg.Mode && cfg.Mode != ModeDisabled) {
			h.limiter.UpdateConfig(cfg.GlobalConfig.ReadConfig, globalIPRead)
		}

	}

	if existing != nil {

		for category, e := range existing.PerCategoryConfig {
			globalIPReadKey := multilimiter.Key(globalIPRead, []byte(category))
			globalIPWriteKey := multilimiter.Key(globalIPWrite, []byte(category))
			c, ok := cfg.PerCategoryConfig[category]

			// if the existing config is not present anymore, delete it
			if ok {
				// if Read config is present in the new config update it,
				// if it's rate.Inf delete it
				if isInfRate(c.ReadConfig) || cfg.Mode == ModeDisabled {
					h.limiter.DeleteConfig(globalIPReadKey)
				} else {
					if !reflect.DeepEqual(e.ReadConfig, c.ReadConfig) || (existing.Mode != cfg.Mode && cfg.Mode != ModeDisabled) {
						h.limiter.UpdateConfig(cfg.PerCategoryConfig[category].ReadConfig, globalIPReadKey)
					}

				}

				// if Write config is present in the new config update it,
				// if it's rate.Inf delete it
				if isInfRate(c.WriteConfig) || cfg.Mode == ModeDisabled {
					h.limiter.DeleteConfig(globalIPWriteKey)
				} else {
					if !reflect.DeepEqual(e.WriteConfig, c.WriteConfig) || (existing.Mode != cfg.Mode && cfg.Mode != ModeDisabled) {
						h.limiter.UpdateConfig(cfg.PerCategoryConfig[category].WriteConfig, globalIPWriteKey)
					}

				}
			} else {
				h.limiter.DeleteConfig(globalIPReadKey)
				h.limiter.DeleteConfig(globalIPWriteKey)
			}
		}

		// add all missing configs from the existing now
		for category, c := range cfg.PerCategoryConfig {
			_, ok := existing.PerCategoryConfig[category]
			if !ok {
				globalIPReadKey := multilimiter.Key(globalIPRead, []byte(category))
				globalIPWriteKey := multilimiter.Key(globalIPWrite, []byte(category))
				if !isInfRate(c.ReadConfig) && cfg.Mode != ModeDisabled {
					h.limiter.UpdateConfig(cfg.PerCategoryConfig[category].ReadConfig, globalIPReadKey)
				}
				if !isInfRate(c.WriteConfig) && cfg.Mode != ModeDisabled {
					h.limiter.UpdateConfig(cfg.PerCategoryConfig[category].WriteConfig, globalIPWriteKey)
				}
			}
		}
	} else {

		// If existing config is nil, no need to reconcile, update with the new config.
		for k, v := range cfg.PerCategoryConfig {
			if !isInfRate(v.WriteConfig) && cfg.Mode != ModeDisabled {
				rKey := multilimiter.Key(globalIPRead, []byte(k))
				h.limiter.UpdateConfig(v.ReadConfig, rKey)
			}
			if !isInfRate(v.ReadConfig) && cfg.Mode != ModeDisabled {
				wKey := multilimiter.Key(globalIPWrite, []byte(k))
				h.limiter.UpdateConfig(v.WriteConfig, wKey)
			}
		}
	}

}

func (h *Handler) ipGlobalLimit(op Operation) *limit {
	if op.Type == OperationTypeExempt {
		return nil
	}

	cfg := h.ipCfg.Load()
	lim := &limit{applyOnServer: false}
	if cfg != nil {
		lim.mode = cfg.Mode
	}

	if op.SourceAddr == nil {
		h.logger.Warn("unknown Source Address (ip global)", "op", op)
		return nil
	}
	switch op.Type {
	case OperationTypeRead:
		lim.desc = IPRateLimiterReadDescLable
		lim.ent = limitedEntity(multilimiter.Key(globalIPRead, metadata.GetIP(op.SourceAddr)))
	case OperationTypeWrite:
		lim.desc = IPRateLimiterWriteDescLable
		lim.ent = limitedEntity(multilimiter.Key(globalIPWrite, metadata.GetIP(op.SourceAddr)))
	default:
		h.logger.Error(fmt.Sprintf("unknown operation type %d", op.Type))
		return nil
	}
	return lim
}

func (h *Handler) ipCategoryLimit(op Operation) *limit {
	if op.Type == OperationTypeExempt || op.Category == "" {
		return nil
	}
	cfg := h.ipCfg.Load()

	// Do not create a limit if the category is not configured
	if _, ok := cfg.PerCategoryConfig[op.Category]; !ok {
		return nil
	}
	lim := &limit{applyOnServer: false}
	if cfg != nil {
		lim.mode = cfg.Mode
	}

	if op.SourceAddr == nil {
		h.logger.Warn("unknown Source Address (ip category)", "op", op)
		return nil
	}
	switch op.Type {
	case OperationTypeRead:
		lim.desc = IPRateLimiterReadDescLable
		lim.ent = limitedEntity(multilimiter.Key(globalIPRead, []byte(op.Category), metadata.GetIP(op.SourceAddr)))
	case OperationTypeWrite:
		lim.desc = IPRateLimiterWriteDescLable
		lim.ent = limitedEntity(multilimiter.Key(globalIPWrite, []byte(op.Category), metadata.GetIP(op.SourceAddr)))
	default:
		h.logger.Error(fmt.Sprintf("unknown operation type %d", op.Type))
		return nil
	}
	return lim
}
