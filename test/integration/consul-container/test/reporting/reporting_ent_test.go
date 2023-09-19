//go:build consulent
// +build consulent

package reporting

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/sdk/testutil/retry"
	libcluster "github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	libtopology "github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
)

func TestServerReporting(t *testing.T) {
	t.Parallel()

	t.Run("Verify reporting agent running only on leader", func(t *testing.T) {
		clusterConfig := &libtopology.ClusterConfig{
			NumServers:  3,
			NumClients:  0,
			Cmd:         `-hcl=log_level = "INFO"`,
			LogConsumer: &libtopology.TestLogConsumer{},
			BuildOpts: &libcluster.BuildOptions{
				Datacenter:             "dc1",
				InjectAutoEncryption:   true,
				InjectGossipEncryption: true,
			},
			ApplyDefaultProxySettings: false,
		}

		cluster, _, _ := libtopology.NewCluster(t, clusterConfig)
		defer terminate(t, cluster)

		client, err := cluster.GetClient(nil, true)
		require.NoError(t, err)

		// confirm leadership acquired
		libcluster.WaitForLeader(t, cluster, client)

		oldLeader, err := cluster.Leader()
		require.NoError(t, err)

		oldLeaderName := oldLeader.GetName()

		oldLeaderReader, err := oldLeader.Logs(context.Background())
		require.NoError(t, err)

		timer := &retry.Timer{Timeout: 1 * time.Minute, Wait: 500 * time.Millisecond}
		retry.RunWith(timer, t, func(r *retry.R) {
			// assert current leader has the agent running since reporting is enabled by default
			verifyLogMessageExists(r, oldLeaderReader, "[INFO]  agent.server.reporting: reporting agent is started")
		})

		followers, err := cluster.Followers()
		require.NoError(t, err)

		// wait for all the logs
		for _, follower := range followers {
			reader, err := follower.Logs(context.Background())
			require.NoError(t, err)
			// assert followers do not have the agent running
			verifyLogMessageNotExists(t, reader, "[INFO]  agent.server.reporting: reporting agent is started")
		}

		// Transfer leader
		_, err = client.Operator().RaftLeaderTransfer("", nil)
		require.NoError(t, err)

		// wait to confirm leadership change
		timer = &retry.Timer{Timeout: 1 * time.Minute, Wait: 500 * time.Millisecond}
		var newLeader libcluster.Agent
		retry.RunWith(timer, t, func(r *retry.R) {
			newLeader, err = cluster.Leader()
			require.NoError(r, err)
			require.NotEqual(r, newLeader.GetName(), oldLeader.GetName())
		})

		// confirm leadership acquired
		libcluster.WaitForLeader(t, cluster, client)

		newFollowers, err := cluster.Followers()
		require.NoError(t, err)

		// verify old leader has the reporting agent stopped
		for _, follower := range newFollowers {
			if follower.GetName() == oldLeaderName {
				reader, err := follower.Logs(context.Background())
				require.NoError(t, err)

				timer := &retry.Timer{Timeout: 1 * time.Minute, Wait: 500 * time.Millisecond}
				retry.RunWith(timer, t, func(r *retry.R) {
					// assert followers do not have the agent running
					verifyLogMessageExists(r, reader, "reporting agent was shut down")
				})
			}
		}

		newLeaderReader, err := newLeader.Logs(context.Background())
		require.NoError(t, err)

		// assert new leader starts the reporting agent
		timer = &retry.Timer{Timeout: 1 * time.Minute, Wait: 500 * time.Millisecond}
		retry.RunWith(timer, t, func(r *retry.R) {
			verifyLogMessageExists(r, newLeaderReader, "[INFO]  agent.server.reporting: reporting agent is started")
		})
	})
}

func verifyLogMessageExists(t *retry.R, reader io.ReadCloser, msg string) {
	found := false
	buf := make([]byte, 50000)
	for {
		n, err := reader.Read(buf)
		if err == io.EOF {
			break
		}

		if err != nil {
			fmt.Println(err)
			continue
		}
		if n > 0 {
			if strings.Contains(string(buf[:n]), msg) {
				found = true
				break
			}
		}
	}
	require.True(t, found, fmt.Sprintf("Expected message not found: %s", msg))
}

func verifyLogMessageNotExists(t *testing.T, reader io.ReadCloser, msg string) {
	found := true
	buf := make([]byte, 50000)
	for {
		n, err := reader.Read(buf)
		if err == io.EOF {
			break
		}

		if err != nil {
			fmt.Println(err)
			continue
		}
		if n > 0 {
			if !strings.Contains(string(buf[:n]), msg) {
				found = false
				break
			}
		}
	}
	require.False(t, found, fmt.Sprintf("Unexpected message found: %s", msg))
}

func terminate(t *testing.T, cluster *libcluster.Cluster) {
	err := cluster.Terminate()
	require.NoError(t, err)
}
