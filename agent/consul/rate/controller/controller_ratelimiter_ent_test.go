//go:build consulent

package controller

import (
	"context"
	"github.com/hashicorp/consul/agent/consul/multilimiter"
	"github.com/hashicorp/consul/agent/consul/rate"
	trate "golang.org/x/time/rate"
	"reflect"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"

	"github.com/stretchr/testify/mock"

	"github.com/hashicorp/consul/agent/consul/controller"

	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/require"
)

func TestNewRateLimitController(t *testing.T) {
	t.Parallel()

	publisher := stream.NewEventPublisher(1 * time.Millisecond)

	c := NewRateLimiterController(newMockReadEntryFunc(t).Execute, publisher, hclog.Default(), newMockUpdater(t))
	require.NotNil(t, c)
}

func TestRateLimitReconcilerUpdate(t *testing.T) {
	cases := map[string]struct {
		entry      structs.ConfigEntry
		assertFunc func(mockUpdater *mockUpdater)
	}{
		"entry deleted update with empty config": {
			entry: nil,
			assertFunc: func(mockUpdater *mockUpdater) {
				mockUpdater.AssertCalled(t, "UpdateIPConfig", rate.IPLimitConfig{})
			},
		},
		"entry with wrong kind do not update config": {
			entry: &structs.BoundAPIGatewayConfigEntry{},
			assertFunc: func(mockUpdater *mockUpdater) {
				mockUpdater.AssertNotCalled(t, "UpdateIPConfig", mock.Anything)
			},
		},
		"entry with parameters update the config": {
			entry: &structs.RateLimitIPConfigEntry{},
			assertFunc: func(mockUpdater *mockUpdater) {
				mockUpdater.AssertCalled(t, "UpdateIPConfig", rate.IPLimitConfig{})
			},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			updater := newMockUpdater(t)
			readEntry := newMockReadEntryFunc(t)
			reconciler := &rateLimiterReconciler{
				readEntry: readEntry.Execute,
				logger:    hclog.Default(),
				updater:   updater,
			}
			readEntry.On("Execute", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(uint64(0), c.entry, nil)
			updater.On("UpdateIPConfig", mock.Anything).Maybe().Return()
			require.NoError(t, reconciler.Reconcile(context.Background(), controller.Request{Kind: structs.RateLimitIPConfig}))
			c.assertFunc(updater)
		})
	}

}

func Test_configEntryToIPLimitConfig(t *testing.T) {

	tests := []struct {
		name  string
		entry *structs.RateLimitIPConfigEntry
		want  rate.IPLimitConfig
	}{
		{name: "empty", entry: &structs.RateLimitIPConfigEntry{}, want: rate.IPLimitConfig{}},
		{name: "nil", entry: nil, want: rate.IPLimitConfig{}},
		{
			name: "some values set", entry: &structs.RateLimitIPConfigEntry{
				Mode:      "enforcing",
				ReadRate:  trate.Limit(20),
				WriteRate: trate.Limit(10),
				PerCategoryLimits: map[structs.OperationCategory]*structs.ReadWriteRatesConfig{
					structs.OperationCategoryACL: {
						ReadRate:  trate.Limit(14),
						WriteRate: trate.Limit(13),
					},
				},
			},
			want: rate.IPLimitConfig{Mode: rate.ModeEnforcing, GlobalConfig: rate.ReadWriteConfig{
				ReadConfig:  limiterConfig(20),
				WriteConfig: limiterConfig(10),
			},
				PerCategoryConfig: map[rate.OperationCategory]rate.ReadWriteConfig{
					rate.OperationCategoryACL: {
						ReadConfig:  limiterConfig(14),
						WriteConfig: limiterConfig(13),
					},
				},
			},
		},
		{
			name: "with nil PerCategoryConfig", entry: &structs.RateLimitIPConfigEntry{
				Mode:      "enforcing",
				ReadRate:  trate.Limit(20),
				WriteRate: trate.Limit(10),
				PerCategoryLimits: map[structs.OperationCategory]*structs.ReadWriteRatesConfig{
					structs.OperationCategoryACL: {
						ReadRate:  trate.Limit(14),
						WriteRate: trate.Limit(13),
					},
					structs.OperationCategoryAutoConfig: nil,
				},
			},
			want: rate.IPLimitConfig{Mode: rate.ModeEnforcing, GlobalConfig: rate.ReadWriteConfig{
				ReadConfig:  limiterConfig(20),
				WriteConfig: limiterConfig(10),
			},
				PerCategoryConfig: map[rate.OperationCategory]rate.ReadWriteConfig{
					rate.OperationCategoryACL: {
						ReadConfig:  limiterConfig(14),
						WriteConfig: limiterConfig(13),
					},
					rate.OperationCategoryAutoConfig: {
						ReadConfig:  multilimiter.LimiterConfig{Rate: trate.Inf},
						WriteConfig: multilimiter.LimiterConfig{Rate: trate.Inf},
					},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := configEntryToIPLimitConfig(tt.entry); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("configEntryToIPLimitConfig() = %v, want %v", got, tt.want)
			}
		})
	}
}
