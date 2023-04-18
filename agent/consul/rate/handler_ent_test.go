//go:build consulent
// +build consulent

package rate

import (
	"github.com/hashicorp/consul/agent/consul/multilimiter"
	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/mock"
	"golang.org/x/time/rate"
	"testing"
)

func TestUpdateIPConfig(t *testing.T) {
	type testCase struct {
		description   string
		configModFunc func(cfg *IPLimitConfig)
		assertFunc    func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig)
	}
	testCases := []testCase{
		{
			description:   "RateLimiter only update once when config does not change.",
			configModFunc: func(cfg *IPLimitConfig) {},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter gets updated when IP GlobalReadConfig changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				rc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.ReadConfig.Rate, Burst: cfg.GlobalConfig.ReadConfig.Burst + 1}
				cfg.GlobalConfig.ReadConfig = rc
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 5)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter gets updated when IP GlobalWriteConfig changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				wc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.WriteConfig.Rate, Burst: cfg.GlobalConfig.WriteConfig.Burst + 1}
				cfg.GlobalConfig.WriteConfig = wc
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 5)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter does not get updated when GlobalMode changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				cfg.Mode = ModePermissive
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter gets updated when IP Per category WriteConfig changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				wc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.WriteConfig.Rate, Burst: cfg.GlobalConfig.WriteConfig.Burst + 1}
				cfg.PerCategoryConfig["test2"] = ReadWriteConfig{WriteConfig: wc, ReadConfig: multilimiter.LimiterConfig{
					Rate: rate.Inf,
				}}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 5)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test2"].WriteConfig, []byte("global.ip.write♣test2"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)

			},
		},
		{
			description: "RateLimiter gets updated when IP Per category ReadConfig changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				rc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.ReadConfig.Rate, Burst: cfg.GlobalConfig.ReadConfig.Burst + 1}
				cfg.PerCategoryConfig["test2"] = ReadWriteConfig{ReadConfig: rc, WriteConfig: multilimiter.LimiterConfig{Rate: rate.Inf}}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 5)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test2"].ReadConfig, []byte("global.ip.read♣test2"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter gets updated when IP Per category WriteConfig changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				wc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.WriteConfig.Rate, Burst: cfg.GlobalConfig.WriteConfig.Burst + 1}
				rc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.ReadConfig.Rate, Burst: cfg.GlobalConfig.ReadConfig.Burst}
				cfg.PerCategoryConfig["test"] = ReadWriteConfig{WriteConfig: wc, ReadConfig: rc}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 5)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter gets updated when IP Per category ReadConfig changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				wc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.WriteConfig.Rate, Burst: cfg.GlobalConfig.WriteConfig.Burst}
				rc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.ReadConfig.Rate, Burst: cfg.GlobalConfig.ReadConfig.Burst + 1}
				cfg.PerCategoryConfig["test"] = ReadWriteConfig{WriteConfig: wc, ReadConfig: rc}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 5)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter do not gets updated for read and deleted for write when IP Per category ReadConfig do not changes and WriteConfig is nil",
			configModFunc: func(cfg *IPLimitConfig) {
				rc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.ReadConfig.Rate, Burst: cfg.GlobalConfig.ReadConfig.Burst + 1}
				cfg.PerCategoryConfig["test"] = ReadWriteConfig{WriteConfig: multilimiter.LimiterConfig{
					Rate: rate.Inf,
				}, ReadConfig: rc}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 5)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 1)
				mockRateLimiter.AssertCalled(t, "DeleteConfig", []byte("global.ip.write♣test"))
			},
		},
		{
			description: "RateLimiter do not gets updated for write and deleted for read when IP Per category ReadConfig do not changes and WriteConfig is nil",
			configModFunc: func(cfg *IPLimitConfig) {
				wc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.WriteConfig.Rate, Burst: cfg.GlobalConfig.WriteConfig.Burst + 1}
				cfg.PerCategoryConfig["test"] = ReadWriteConfig{ReadConfig: multilimiter.LimiterConfig{
					Rate: rate.Inf,
				}, WriteConfig: wc}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 5)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 1)
				mockRateLimiter.AssertCalled(t, "DeleteConfig", []byte("global.ip.read♣test"))
			},
		},
		{
			description: "RateLimiter gets updated  when IP Per category WriteConfig/ReadConfig changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				rc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.ReadConfig.Rate, Burst: cfg.GlobalConfig.ReadConfig.Burst + 1}
				wc := multilimiter.LimiterConfig{Rate: cfg.GlobalConfig.WriteConfig.Rate, Burst: cfg.GlobalConfig.WriteConfig.Burst + 1}
				cfg.PerCategoryConfig["test2"] = ReadWriteConfig{WriteConfig: wc, ReadConfig: rc}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 6)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter gets updated when IP Per category WriteConfig/ReadConfig changes.",
			configModFunc: func(cfg *IPLimitConfig) {
				cfg.GlobalConfig = infReadRateConfig()
				cfg.PerCategoryConfig = make(map[OperationCategory]ReadWriteConfig)
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 4)
				mockRateLimiter.AssertCalled(t, "DeleteConfig", []byte("global.ip.write♣test"))
				mockRateLimiter.AssertCalled(t, "DeleteConfig", []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "DeleteConfig", []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "DeleteConfig", []byte("global.ip.write"))
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.description, func(t *testing.T) {
			readCfg := multilimiter.LimiterConfig{Rate: 100, Burst: 100}
			writeCfg := multilimiter.LimiterConfig{Rate: 99, Burst: 99}
			hcfg := &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  readCfg,
						WriteConfig: writeCfg,
					},
				},
			}
			cfg := &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  readCfg,
					WriteConfig: writeCfg,
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {WriteConfig: writeCfg, ReadConfig: readCfg},
				},
			}
			mockRateLimiter := multilimiter.NewMockRateLimiter(t)
			mockRateLimiter.On("UpdateConfig", mock.Anything, mock.Anything).Return()
			mockRateLimiter.On("DeleteConfig", mock.Anything).Maybe().Return()
			logger := hclog.NewNullLogger()
			handler := NewHandlerWithLimiter(*hcfg, mockRateLimiter, logger)
			mockRateLimiter.Calls = nil
			handler.UpdateIPConfig(*cfg)
			newCfg := cfg.DeepCopy()
			tc.configModFunc(newCfg)
			handler.UpdateIPConfig(*newCfg)
			tc.assertFunc(mockRateLimiter, newCfg)
		})
	}
}
