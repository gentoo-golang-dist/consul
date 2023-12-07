//go:build consulent

package ratelimit

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libtopology "github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
)

const (
	retryableErrorMsgIP    = "Unexpected response code: 429 (rpc error making call: rate limit exceeded, try again later or against a different server)"
	nonRetryableErrorMsgIP = "Unexpected response code: 503 (rpc error making call: rate limit exceeded for operation that can only be performed by the leader, try again later)"
)

func TestServerRequestRateLimitIP(t *testing.T) {
	t.Skip()
	type action struct {
		function           func(client *api.Client) error
		rateLimitOperation string
		rateLimitType      string
	}
	type operation struct {
		action            action
		repeatTimes       int
		expectedErrorMsg  string
		expectExceededLog bool
		expectMetric      bool
	}
	type testCase struct {
		description                 string
		applyRateLimitIPConfigEntry func(client *api.Client, config *api.RateLimitIPConfigEntry) error
		rateLimitIPConfig           api.RateLimitIPConfigEntry
		operations                  []operation
	}

	consulServerGlobalLimitCmd := `-hcl=limits { request_limits { mode = "enforcing" read_rate = 100 write_rate = 100 }}`
	// putKV and getKV are net/RPC calls
	putKV := action{
		function: func(client *api.Client) error {
			_, err := client.KV().Put(&api.KVPair{Key: "foo", Value: []byte("bar")}, &api.WriteOptions{})
			return err
		},
		rateLimitOperation: "KVS.Apply",
		rateLimitType:      "ip/write",
	}
	getKV := action{
		function: func(client *api.Client) error {
			_, _, err := client.KV().Get("foo", &api.QueryOptions{})
			return err
		},
		rateLimitOperation: "KVS.Get",
		rateLimitType:      "ip/read",
	}
	// listPartition and putPartition are gRPC calls
	listPartition := action{
		function: func(client *api.Client) error {
			ctx := context.Background()
			_, _, err := client.Partitions().List(ctx, nil)
			return err
		},
		rateLimitOperation: "/partition.PartitionService/List",
		rateLimitType:      "ip/read",
	}

	putPartition := action{
		function: func(client *api.Client) error {
			ctx := context.Background()
			p := api.Partition{
				Name: "ptest",
			}
			_, _, err := client.Partitions().Create(ctx, &p, nil)
			return err
		},
		rateLimitOperation: "/partition.PartitionService/Write",
		rateLimitType:      "ip/write",
	}

	getConfigEntry := action{
		function: func(client *api.Client) error {
			_, _, err := client.ConfigEntries().Get("control-plane-request-limit", "test", nil)
			return err
		},
		rateLimitOperation: "ConfigEntry.Get",
		rateLimitType:      "ip/read",
	}

	testCases := []testCase{
		// net/rpc
		{
			description: "HTTP & net-RPC: disabled mode, should allow all",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "disabled", // {permissive, enforcing, disabled}
				ReadRate:  0,
				WriteRate: 1,
			},
			operations: []operation{
				{
					action:            putKV,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            getKV,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       3,
				},
			},
		},
		{
			description: "HTTP & net-RPC: permissive mode, should alert the read",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "permissive", // {permissive, enforcing, disabled}
				ReadRate:  0,
				WriteRate: 1,
			},
			operations: []operation{
				{
					action:            putKV,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            getKV,
					expectedErrorMsg:  "",
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "HTTP & net-RPC: enforcing mode, should fail the read",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  0,
				WriteRate: 1,
			},
			operations: []operation{
				{
					action:            putKV,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            getKV,
					expectedErrorMsg:  retryableErrorMsgIP,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "HTTP & net-RPC: enforcing mode, should fail the write",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  1,
				WriteRate: 0.1,
			},
			operations: []operation{
				{
					action:            putKV,
					expectedErrorMsg:  nonRetryableErrorMsgIP,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       5,
				},
				{
					action:            getKV,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "HTTP & net-RPC: enforcing mode, should fail the category read but could read other category",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  10,
				WriteRate: 10,
				KV: &api.ReadWriteRatesConfig{
					ReadRate:  0,
					WriteRate: 1,
				},
				ConfigEntry: &api.ReadWriteRatesConfig{
					ReadRate:  1,
					WriteRate: 1,
				},
			},
			operations: []operation{
				{
					action:            putKV,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            getKV,
					expectedErrorMsg:  retryableErrorMsgIP,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
				{
					action:            getConfigEntry,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "HTTP & net-RPC: enforcing mode, should fail the category and other categories",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  0.5,         // our burst multiplier is 10
				WriteRate: 10,
				KV: &api.ReadWriteRatesConfig{
					ReadRate:  0,
					WriteRate: 1,
				},
				ConfigEntry: &api.ReadWriteRatesConfig{
					ReadRate:  10,
					WriteRate: 10,
				},
			},
			operations: []operation{
				{
					action:            putKV,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            getKV,
					expectedErrorMsg:  retryableErrorMsgIP,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       10,
				},
				{
					action:            getConfigEntry,
					expectedErrorMsg:  retryableErrorMsgIP,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
			},
		},
		// grpc
		{
			description: "HTTP & GRPC: disabled mode, should allow all",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "disabled", // {permissive, enforcing, disabled}
				ReadRate:  0,
				WriteRate: 1,
			},
			operations: []operation{
				{
					action:            putPartition,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            listPartition,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       3,
				},
			},
		},
		{
			description: "HTTP & GRPC: permissive mode, should alert the read",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "permissive", // {permissive, enforcing, disabled}
				ReadRate:  0,
				WriteRate: 1,
			},
			operations: []operation{
				{
					action:            putPartition,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            listPartition,
					expectedErrorMsg:  "",
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "HTTP & GRPC: enforcing mode, should fail the read",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  0,
				WriteRate: 1,
			},
			operations: []operation{
				{
					action:            putPartition,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            listPartition,
					expectedErrorMsg:  retryableErrorMsg,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "HTTP & GRPC: enforcing mode, should fail the write",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  1,
				WriteRate: 0.1,
			},
			operations: []operation{
				{
					action:            putPartition,
					expectedErrorMsg:  nonRetryableErrorMsg,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       5,
				},
				{
					action:            listPartition,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "HTTP & GRPC: enforcing mode, should fail the category read but could read other category",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  10,
				WriteRate: 10,
				Tenancy: &api.ReadWriteRatesConfig{
					ReadRate:  0,
					WriteRate: 1,
				},
				ConfigEntry: &api.ReadWriteRatesConfig{
					ReadRate:  1,
					WriteRate: 1,
				},
			},
			operations: []operation{
				{
					action:            putPartition,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            listPartition,
					expectedErrorMsg:  retryableErrorMsg,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
				{
					action:            getConfigEntry,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "HTTP & GRPC: enforcing mode, should fail the category and other categories",
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  0.5,         // our burst multiplier is 10
				WriteRate: 10,
				Tenancy: &api.ReadWriteRatesConfig{
					ReadRate:  0,
					WriteRate: 1,
				},
				ConfigEntry: &api.ReadWriteRatesConfig{
					ReadRate:  10,
					WriteRate: 10,
				},
			},
			operations: []operation{
				{
					action:            putPartition,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            listPartition,
					expectedErrorMsg:  retryableErrorMsg,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       10,
				},
				{
					action:            getConfigEntry,
					expectedErrorMsg:  retryableErrorMsgIP,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.description, func(t *testing.T) {
			t.Parallel()
			clusterConfig := &libtopology.ClusterConfig{
				NumServers:  1,
				NumClients:  1,
				Cmd:         consulServerGlobalLimitCmd,
				LogConsumer: &libtopology.TestLogConsumer{},
				BuildOpts: &libcluster.BuildOptions{
					Datacenter:             "dc1",
					InjectAutoEncryption:   true,
					InjectGossipEncryption: true,
				},
				ApplyDefaultProxySettings: false,
			}

			cluster, client := setupClusterAndClient(t, clusterConfig, false)
			defer terminate(t, cluster)

			err := tc.applyRateLimitIPConfigEntry(client, &tc.rateLimitIPConfig)
			require.NoError(t, err)

			fmt.Println("WAIT FOR THE CONFIG TAKING EFFECT")
			time.Sleep(1 * time.Second)

			// perform actions and validate returned errors to client
			for _, op := range tc.operations {
				var err error
				for i := 0; i < op.repeatTimes; i++ {
					err = op.action.function(client)
				}

				if len(op.expectedErrorMsg) > 0 {
					require.Error(t, err)
					require.Equal(t, op.expectedErrorMsg, err.Error())
				} else {
					require.NoError(t, err)
				}
			}

			for _, op := range tc.operations {
				timer := &retry.Timer{Timeout: 15 * time.Second, Wait: 500 * time.Millisecond}
				retry.RunWith(timer, t, func(r *retry.R) {
					checkForMetric(t, cluster, op.action.rateLimitOperation, op.action.rateLimitType, tc.rateLimitIPConfig.Mode, op.expectMetric)

					// validate logs
					// putting this last as there are cases where logs
					// were not present in consumer when assertion was made.
					checkLogsForMessage(t, clusterConfig.LogConsumer.Msgs,
						fmt.Sprintf("[DEBUG] agent.server.rpc-rate-limit: RPC exceeded allowed rate limit: rpc=%s", op.action.rateLimitOperation),
						op.action.rateLimitOperation, "exceeded", op.expectExceededLog)

				})
			}
		})
	}
}

func TestServerRequestRateLimitIPInMemory(t *testing.T) {
	t.Skip()
	type action struct {
		function           func(client *api.Client) error
		rateLimitOperation string
		rateLimitType      string
	}
	type operation struct {
		action            action
		repeatTimes       int
		expectedErrorMsg  string
		expectExceededLog bool
		expectMetric      bool
	}
	type testCase struct {
		description                 string
		cmd                         string
		applyRateLimitIPConfigEntry func(client *api.Client, config *api.RateLimitIPConfigEntry) error
		rateLimitIPConfig           api.RateLimitIPConfigEntry
		operations                  []operation
	}

	consulServerGlobalLimitCmd := `-hcl=limits { request_limits { mode = "enforcing" read_rate = 100 write_rate = 100 }}`

	listNamespace := action{
		function: func(client *api.Client) error {
			n := &api.QueryOptions{
				Namespace: "testNameSpace",
			}
			_, _, err := client.Namespaces().List(n)
			return err
		},
		rateLimitOperation: "Namespace.List",
		rateLimitType:      "ip/read",
	}

	putNamespace := action{
		function: func(client *api.Client) error {
			n := &api.Namespace{
				Name: "testNameSpace",
			}
			_, _, err := client.Namespaces().Create(n, nil)
			return err
		},
		rateLimitOperation: "Namespace.Write",
		rateLimitType:      "ip/write",
	}

	getConfigEntry := action{
		function: func(client *api.Client) error {
			_, _, err := client.ConfigEntries().Get("control-plane-request-limit", "test", nil)
			return err
		},
		rateLimitOperation: "ConfigEntry.Get",
		rateLimitType:      "ip/read",
	}

	testCases := []testCase{
		{
			description: "In memory call: enforcing mode, should fail the read",
			cmd:         consulServerGlobalLimitCmd,
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  0,
				WriteRate: 1,
			},
			operations: []operation{
				{
					action:            putNamespace,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            listNamespace,
					expectedErrorMsg:  retryableErrorMsg,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "In memory call: enforcing mode, should fail the category read but could read other category",
			cmd:         consulServerGlobalLimitCmd,
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  10,
				WriteRate: 10,
				Tenancy: &api.ReadWriteRatesConfig{
					ReadRate:  0,
					WriteRate: 1,
				},
				ConfigEntry: &api.ReadWriteRatesConfig{
					ReadRate:  1,
					WriteRate: 1,
				},
			},
			operations: []operation{
				{
					action:            putNamespace,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            listNamespace,
					expectedErrorMsg:  retryableErrorMsg,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
				{
					action:            getConfigEntry,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
			},
		},
		{
			description: "In memory call: enforcing mode, should fail the category and other categories",
			cmd:         consulServerGlobalLimitCmd,
			applyRateLimitIPConfigEntry: func(client *api.Client, config *api.RateLimitIPConfigEntry) error {
				_, _, err := client.ConfigEntries().Set(config, nil)
				return err
			},
			rateLimitIPConfig: api.RateLimitIPConfigEntry{
				Kind:      "control-plane-request-limit",
				Name:      "test",
				Mode:      "enforcing", // {permissive, enforcing, disabled}
				ReadRate:  0.5,         // our burst multiplier is 10
				WriteRate: 10,
				Tenancy: &api.ReadWriteRatesConfig{
					ReadRate:  0,
					WriteRate: 1,
				},
				ConfigEntry: &api.ReadWriteRatesConfig{
					ReadRate:  10,
					WriteRate: 10,
				},
			},
			operations: []operation{
				{
					action:            putNamespace,
					expectedErrorMsg:  "",
					expectExceededLog: false,
					expectMetric:      false,
					repeatTimes:       1,
				},
				{
					action:            listNamespace,
					expectedErrorMsg:  retryableErrorMsg,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       10,
				},
				{
					action:            getConfigEntry,
					expectedErrorMsg:  retryableErrorMsg,
					expectExceededLog: true,
					expectMetric:      true,
					repeatTimes:       1,
				},
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.description, func(t *testing.T) {
			t.Parallel()
			clusterConfig := &libtopology.ClusterConfig{
				NumServers:  1,
				NumClients:  0,
				Cmd:         tc.cmd,
				LogConsumer: &libtopology.TestLogConsumer{},
				BuildOpts: &libcluster.BuildOptions{
					Datacenter:             "dc1",
					InjectAutoEncryption:   true,
					InjectGossipEncryption: true,
				},
				ApplyDefaultProxySettings: false,
			}

			cluster, client := setupClusterAndClient(t, clusterConfig, true)
			defer terminate(t, cluster)

			err := tc.applyRateLimitIPConfigEntry(client, &tc.rateLimitIPConfig)
			require.NoError(t, err)

			fmt.Println("WAIT FOR THE CONFIG TAKING EFFECT")
			time.Sleep(1 * time.Second)

			// perform actions and validate returned errors to client
			for _, op := range tc.operations {
				var err error
				for i := 0; i < op.repeatTimes; i++ {
					err = op.action.function(client)
				}

				if len(op.expectedErrorMsg) > 0 {
					require.Error(t, err)
					require.Equal(t, op.expectedErrorMsg, err.Error())
				} else {
					require.NoError(t, err)
				}
			}

			for _, op := range tc.operations {
				timer := &retry.Timer{Timeout: 15 * time.Second, Wait: 500 * time.Millisecond}
				retry.RunWith(timer, t, func(r *retry.R) {
					checkForMetric(t, cluster, op.action.rateLimitOperation, op.action.rateLimitType, tc.rateLimitIPConfig.Mode, op.expectMetric)

					// validate logs
					// putting this last as there are cases where logs
					// were not present in consumer when assertion was made.
					checkLogsForMessage(t, clusterConfig.LogConsumer.Msgs,
						fmt.Sprintf("[DEBUG] agent.server.rpc-rate-limit: RPC exceeded allowed rate limit: rpc=%s", op.action.rateLimitOperation),
						op.action.rateLimitOperation, "exceeded", op.expectExceededLog)

				})
			}
		})
	}
}
