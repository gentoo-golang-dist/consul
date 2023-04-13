//go:build consulent
// +build consulent

package rate

import (
	"github.com/hashicorp/consul/agent/consul/multilimiter"
	"reflect"
)

type IPLimitConfig struct {
	Mode Mode
	// GlobalConfig  configures the global rate limiter for read/write operations.
	GlobalConfig ReadWriteConfig

	PerCategoryConfig map[OperationCategory]ReadWriteConfig
}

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
	if isInfRate(cfg.GlobalConfig.WriteConfig) {
		h.limiter.DeleteConfig(globalIPWrite)
	} else {
		if existing == nil || !reflect.DeepEqual(existing.GlobalConfig.WriteConfig, cfg.GlobalConfig.WriteConfig) {
			h.limiter.UpdateConfig(cfg.GlobalConfig.WriteConfig, globalIPWrite)
		}
	}
	if isInfRate(cfg.GlobalConfig.ReadConfig) {
		h.limiter.DeleteConfig(globalIPRead)
	} else {
		if existing == nil || !reflect.DeepEqual(existing.GlobalConfig.ReadConfig, cfg.GlobalConfig.ReadConfig) {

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
				if isInfRate(c.ReadConfig) {
					h.limiter.DeleteConfig(globalIPReadKey)
				} else {
					if !reflect.DeepEqual(e.ReadConfig, c.ReadConfig) {
						h.limiter.UpdateConfig(cfg.PerCategoryConfig[category].ReadConfig, globalIPReadKey)
					}

				}

				// if Write config is present in the new config update it,
				// if it's rate.Inf delete it
				if isInfRate(c.WriteConfig) {
					h.limiter.DeleteConfig(globalIPWriteKey)
				} else {
					if !reflect.DeepEqual(e.WriteConfig, c.WriteConfig) {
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
				if !isInfRate(c.ReadConfig) {
					h.limiter.UpdateConfig(cfg.PerCategoryConfig[category].ReadConfig, globalIPReadKey)
				}
				if !isInfRate(c.WriteConfig) {
					h.limiter.UpdateConfig(cfg.PerCategoryConfig[category].WriteConfig, globalIPWriteKey)
				}
			}
		}
	} else {

		// If existing config is nil, no need to reconcile, update with the new config.
		for k, v := range cfg.PerCategoryConfig {
			rKey := multilimiter.Key(globalIPRead, []byte(k))
			wKey := multilimiter.Key(globalIPWrite, []byte(k))
			h.limiter.UpdateConfig(v.ReadConfig, rKey)
			h.limiter.UpdateConfig(v.WriteConfig, wKey)
		}
	}

}
