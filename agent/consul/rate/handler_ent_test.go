//go:build consulent
// +build consulent

package rate

import (
	"github.com/hashicorp/consul/agent/consul/multilimiter"
	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"golang.org/x/time/rate"
	"net"
	"net/netip"
	"testing"
)

func TestUpdateIPConfig(t *testing.T) {
	type testCase struct {
		description   string
		initConfig    func() *IPLimitConfig
		configModFunc func(cfg *IPLimitConfig)
		assertFunc    func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig)
	}
	testCases := []testCase{
		{
			description: "RateLimiter only update once when config does not change.",
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
			configModFunc: func(cfg *IPLimitConfig) {},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter gets updated when IP GlobalReadConfig changes.",
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			description: "RateLimiter gets updated when IP Per category WriteConfig changes.",
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
			initConfig: func() *IPLimitConfig {
				return initConfigDefault()
			},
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
		{
			description: "RateLimiter gets updated when IP Per category ReadConfig changes.",
			initConfig: func() *IPLimitConfig {
				return &IPLimitConfig{}
			},
			configModFunc: func(cfg *IPLimitConfig) {
				wc := multilimiter.LimiterConfig{Rate: 1, Burst: 10}
				rc := multilimiter.LimiterConfig{Rate: 0, Burst: 0}
				cfg.Mode = ModeEnforcing
				cfg.GlobalConfig = ReadWriteConfig{WriteConfig: wc, ReadConfig: rc}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 2)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
			},
		},
		{
			description: "RateLimiter gets updated when Mode is enforcing",
			initConfig: func() *IPLimitConfig {
				cfg := initConfigDefault()
				rc := multilimiter.LimiterConfig{Rate: 20, Burst: 20}
				wc := multilimiter.LimiterConfig{Rate: 30, Burst: 30}
				cfg.PerCategoryConfig["test"] = ReadWriteConfig{WriteConfig: wc, ReadConfig: rc}
				cfg.Mode = ModeDisabled
				return cfg
			},
			configModFunc: func(cfg *IPLimitConfig) {
				cfg.Mode = ModeEnforcing
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 2)
			},
		},
		{
			description: "RateLimiter gets updated when Mode is permissive",
			initConfig: func() *IPLimitConfig {
				cfg := initConfigDefault()
				rc := multilimiter.LimiterConfig{Rate: 20, Burst: 20}
				wc := multilimiter.LimiterConfig{Rate: 30, Burst: 30}
				cfg.PerCategoryConfig["test"] = ReadWriteConfig{WriteConfig: wc, ReadConfig: rc}
				cfg.Mode = ModeDisabled
				return cfg
			},
			configModFunc: func(cfg *IPLimitConfig) {
				cfg.Mode = ModePermissive
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 2)
			},
		},
		{
			description: "RateLimiter gets updated when Mode stay disabled",
			initConfig: func() *IPLimitConfig {
				cfg := initConfigDefault()
				cfg.PerCategoryConfig = nil
				cfg.Mode = ModeDisabled
				return cfg
			},
			configModFunc: func(cfg *IPLimitConfig) {
				rc := multilimiter.LimiterConfig{Rate: 20, Burst: 20}
				wc := multilimiter.LimiterConfig{Rate: 30, Burst: 30}
				cfg.PerCategoryConfig = map[OperationCategory]ReadWriteConfig{
					"test": {WriteConfig: wc, ReadConfig: rc},
				}
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNotCalled(t, "UpdateConfig")
				mockRateLimiter.AssertNotCalled(t, "DeleteConfig")
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.description, func(t *testing.T) {

			hcfg := &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
				},
			}

			mockRateLimiter := multilimiter.NewMockRateLimiter(t)
			mockRateLimiter.On("UpdateConfig", mock.Anything, mock.Anything).Return()
			mockRateLimiter.On("DeleteConfig", mock.Anything).Maybe().Return()
			logger := hclog.NewNullLogger()
			handler := NewHandlerWithLimiter(*hcfg, mockRateLimiter, logger)
			mockRateLimiter.Calls = nil
			cfg := tc.initConfig()
			handler.UpdateIPConfig(*cfg)
			newCfg := cfg.DeepCopy()
			tc.configModFunc(newCfg)
			handler.UpdateIPConfig(*newCfg)
			tc.assertFunc(mockRateLimiter, newCfg)
		})
	}
}

func initConfigDefault() *IPLimitConfig {
	readCfg := multilimiter.LimiterConfig{Rate: 100, Burst: 100}
	writeCfg := multilimiter.LimiterConfig{Rate: 99, Burst: 99}
	return &IPLimitConfig{
		Mode: ModeEnforcing,
		GlobalConfig: ReadWriteConfig{
			ReadConfig:  readCfg,
			WriteConfig: writeCfg,
		},
		PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
			"test": {WriteConfig: writeCfg, ReadConfig: readCfg},
		},
	}
}

func TestAllowIP(t *testing.T) {
	type testCase struct {
		description string
		hCfg        *HandlerConfig
		ipCfg       *IPLimitConfig
		op          Operation
		assertFunc  func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig)
		IsServer    bool
	}
	testCases := []testCase{
		{
			description: "IP rate limiter should be applied in the global ip limit",
			hCfg: &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			ipCfg: &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			op: Operation{
				Name:       "foo/bar",
				SourceAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("10.0.136.225:33484")),
				Type:       0,
				Category:   "",
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
				mockRateLimiter.AssertNumberOfCalls(t, "Allow", 2)
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.read"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣10.0.136.225"))
			},
		},
		{
			description: "IP rate limiter should be applied in the category ip limit",
			hCfg: &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			ipCfg: &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			op: Operation{
				Name:       "foo/bar",
				SourceAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:1234")),
				Type:       0,
				Category:   "test",
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
				mockRateLimiter.AssertNumberOfCalls(t, "Allow", 3)
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.read"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣127.0.0.1"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣test♣127.0.0.1"))
			},
		},
		{
			description: "IP rate limiter should ignore if the operation category is not in the rate limit config",
			hCfg: &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			ipCfg: &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			op: Operation{
				Name:       "foo/bar",
				SourceAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:1234")),
				Type:       0,
				Category:   "fake",
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
				mockRateLimiter.AssertNumberOfCalls(t, "Allow", 2)
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.read"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣127.0.0.1"))
			},
		},
		{
			description: "IP rate limiter should be applied if multiple categories present",
			hCfg: &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			ipCfg: &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
					"category": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			op: Operation{
				Name:       "foo/bar",
				SourceAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:1234")),
				Type:       0,
				Category:   "test",
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 6)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["category"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["category"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
				mockRateLimiter.AssertNumberOfCalls(t, "Allow", 3)
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.read"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣127.0.0.1"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣test♣127.0.0.1"))
			},
		},
		{
			description: "IP rate limiter should NOT be applied if the source address is nil",
			hCfg: &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			ipCfg: &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			op: Operation{
				Name:       "foo/bar",
				SourceAddr: nil,
				Type:       0,
				Category:   "",
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
				mockRateLimiter.AssertNumberOfCalls(t, "Allow", 1)
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.read"))
			},
		},
		{
			description: "IP rate limiter should NOT be applied if request coming from another server",
			hCfg: &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			ipCfg: &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			op: Operation{
				Name:       "foo/bar",
				SourceAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("10.245.255.1:1234")),
				Type:       0,
				Category:   "",
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
				mockRateLimiter.AssertNumberOfCalls(t, "Allow", 1)
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.read"))
			},
			IsServer: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.description, func(t *testing.T) {
			mockRateLimiter := multilimiter.NewMockRateLimiter(t)
			mockRateLimiter.On("UpdateConfig", mock.Anything, mock.Anything).Return()
			mockRateLimiter.On("DeleteConfig", mock.Anything).Maybe().Return()
			mockRateLimiter.On("Allow", mock.Anything).Return(func(entity multilimiter.LimitedEntity) bool { return true })
			logger := hclog.NewNullLogger()
			delegate := NewMockServersStatusProvider(t)
			delegate.On("IsLeader").Return(true).Maybe()
			delegate.On("IsServer", mock.Anything).Return(tc.IsServer).Maybe()
			handler := NewHandlerWithLimiter(*tc.hCfg, mockRateLimiter, logger)
			assert.EqualValues(t, *handler.ipCfg.Load(), IPLimitConfig{})
			handler.Register(delegate)
			mockRateLimiter.Calls = nil
			handler.UpdateIPConfig(*tc.ipCfg)
			handler.Allow(tc.op)
			tc.assertFunc(mockRateLimiter, tc.ipCfg)
		})
	}
}

func TestAllowAllLimits(t *testing.T) {
	type testCase struct {
		description string
		hCfg        *HandlerConfig
		ipCfg       *IPLimitConfig
		op          Operation
		assertFunc  func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig, allow bool, throttledLimits []limit)
	}
	testCases := []testCase{
		{
			description: "For each operation, IP rate limiters should all be applied",
			hCfg: &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			ipCfg: &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
					"category": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			op: Operation{
				Name:       "foo/bar",
				SourceAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:1234")),
				Type:       0,
				Category:   "test",
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig, allow bool, throttledLimits []limit) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 6)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["category"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["category"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
				mockRateLimiter.AssertNumberOfCalls(t, "Allow", 3)
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.read"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣127.0.0.1"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣test♣127.0.0.1"))
				assert.Equal(t, allow, false)
				assert.Equal(t, string(throttledLimits[0].ent.Key()), "global.read♣")
				assert.Equal(t, string(throttledLimits[1].ent.Key()), "global.ip.read♣test♣127.0.0.1♣")
			},
		},
		{
			description: "For each operation, IP rate limiters should not apply to undefined category",
			hCfg: &HandlerConfig{
				GlobalLimitConfig: GlobalLimitConfig{
					Mode: ModeEnforcing,
					ReadWriteConfig: ReadWriteConfig{
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			ipCfg: &IPLimitConfig{
				Mode: ModeEnforcing,
				GlobalConfig: ReadWriteConfig{
					ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
				},
				PerCategoryConfig: map[OperationCategory]ReadWriteConfig{
					"test": {
						ReadConfig:  multilimiter.LimiterConfig{Rate: 1, Burst: 1},
						WriteConfig: multilimiter.LimiterConfig{Rate: 1, Burst: 1},
					},
				},
			},
			op: Operation{
				Name:       "foo/bar",
				SourceAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:1234")),
				Type:       0,
				Category:   "category",
			},
			assertFunc: func(mockRateLimiter *multilimiter.MockRateLimiter, cfg *IPLimitConfig, allow bool, throttledLimits []limit) {
				mockRateLimiter.AssertNumberOfCalls(t, "UpdateConfig", 4)
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.ReadConfig, []byte("global.ip.read"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.GlobalConfig.WriteConfig, []byte("global.ip.write"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].ReadConfig, []byte("global.ip.read♣test"))
				mockRateLimiter.AssertCalled(t, "UpdateConfig", cfg.PerCategoryConfig["test"].WriteConfig, []byte("global.ip.write♣test"))
				mockRateLimiter.AssertNumberOfCalls(t, "DeleteConfig", 0)
				mockRateLimiter.AssertNumberOfCalls(t, "Allow", 2)
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.read"))
				mockRateLimiter.AssertCalled(t, "Allow", limitedEntity("global.ip.read♣127.0.0.1"))
				assert.Equal(t, allow, false)
				assert.Len(t, throttledLimits, 1)
				assert.Equal(t, string(throttledLimits[0].ent.Key()), "global.read♣")
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.description, func(t *testing.T) {
			mockRateLimiter := multilimiter.NewMockRateLimiter(t)
			mockRateLimiter.On("UpdateConfig", mock.Anything, mock.Anything).Return()
			mockRateLimiter.On("DeleteConfig", mock.Anything).Maybe().Return()
			mockRateLimiter.On("Allow", mock.Anything).Return(
				func(entity multilimiter.LimitedEntity) bool {
					if string(entity.Key()) == "global.read♣" {
						return false
					}
					if string(entity.Key()) == "global.ip.read♣test♣127.0.0.1♣" {
						return false
					}
					return true
				},
			)
			logger := hclog.NewNullLogger()
			delegate := NewMockServersStatusProvider(t)
			delegate.On("IsLeader").Return(true).Maybe()
			delegate.On("IsServer", mock.Anything).Return(false).Maybe()
			handler := NewHandlerWithLimiter(*tc.hCfg, mockRateLimiter, logger)
			assert.EqualValues(t, *handler.ipCfg.Load(), IPLimitConfig{})
			handler.Register(delegate)
			mockRateLimiter.Calls = nil
			handler.UpdateIPConfig(*tc.ipCfg)
			allow, throttledLimits := handler.allowAllLimits(handler.limits(tc.op), false)
			tc.assertFunc(mockRateLimiter, tc.ipCfg, allow, throttledLimits)
		})
	}
}
