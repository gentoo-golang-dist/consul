package template

var funcsTemplateSource = `
package {{.PackageName}}

import (
	"testing"
	"os"
	"fmt"
	"encoding/json"
	"os/exec"
	"bytes"
	"strings"

	consulapi "github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/cluster"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/topology"
	"github.com/hashicorp/consul/test/integration/consul-container/libs/utils"
	"github.com/stretchr/testify/require"
	"github.com/hashicorp/go-version"
)

type agentConfig struct {
	nodeName        string
	nodeID          string
	externalDataDir string
	ACLEnabled 	    bool
	TokenBootstrap  string
}

func startConsul(t *testing.T, ac agentConfig, postUpgradeAssertion func(t *testing.T, c *consulapi.Client)) {
	var (
		clstr *cluster.Cluster
		err   error
	)

	t.Helper()

	config := topology.ClusterConfig{
		NumServers: 1,
		NumClients: 0,
		BuildOpts: &cluster.BuildOptions{
			Datacenter:           "dc1",
			ConsulVersion:        utils.TargetVersion,
			InjectAutoEncryption: false,
		},
		ApplyDefaultProxySettings: true,
	}
	config.BuildOpts.ACLEnabled = ac.ACLEnabled

	require.NotEmpty(t, config.BuildOpts.Datacenter)
	require.True(t, config.NumServers > 0)

	opts := cluster.BuildOptions{
		Datacenter:             config.BuildOpts.Datacenter,
		InjectAutoEncryption:   config.BuildOpts.InjectAutoEncryption,
		InjectGossipEncryption: true,
		AllowHTTPAnyway:        true,
		ConsulVersion:          config.BuildOpts.ConsulVersion,
		ACLEnabled:             config.BuildOpts.ACLEnabled,
		LogStore:               config.BuildOpts.LogStore,
	}
	ctx := cluster.NewBuildContext(t, opts)

	serverConf := cluster.NewConfigBuilder(ctx).
		Bootstrap(config.NumServers).
		NodeID(ac.nodeID).
		Peering(true).
		ToAgentConfig(t)
	t.Logf("%s server config: \n%s", opts.Datacenter, serverConf.JSON)

	serverConf.NodeName = ac.nodeName
	serverConf.ExternalDataDir = ac.externalDataDir
	serverConf.TokenBootstrap = ac.TokenBootstrap

	// optional
	if config.LogConsumer != nil {
		serverConf.LogConsumer = config.LogConsumer
	}

	t.Logf("Cluster config:\n%s", serverConf.JSON)

	// optional custom cmd
	if config.Cmd != "" {
		serverConf.Cmd = append(serverConf.Cmd, config.Cmd)
	}

	if config.ExposedPorts != nil {
		clstr, err = cluster.New(t, []cluster.Config{*serverConf}, config.ExposedPorts...)
	} else {
		clstr, err = cluster.NewN(t, *serverConf, config.NumServers)
	}
	require.NoError(t, err)
	// builder generates certs for us, so copy them back
	if opts.InjectAutoEncryption {
		clstr.CACert = serverConf.CACert
	}

	// // Use the client agent as the HTTP endpoint since we will not rotate it in many tests.
	var client *consulapi.Client
	if config.NumClients > 0 {
		clientNode := clstr.Agents[config.NumServers]
		client = clientNode.GetClient()
	} else {
		client = clstr.Agents[0].GetClient()
	}

	// fmt.Println("Sleep for debug")
	// time.Sleep(999 * time.Second)

	cluster.WaitForLeader(t, clstr, client)
	cluster.WaitForMembers(t, client, config.NumServers+config.NumClients)

	postUpgradeAssertion(t, client)
}

// compareVersionToVersionFile compares the major and minor version number between
// expectedVersionStr and the version parsed from versionFilePath.
// It returns error if the version in versionFilePath doesn't match expectedVersionStr
func compareVersionToVersionFile(expectedVersionStr string, versionFilePath string) error {
	str, err := os.ReadFile(versionFilePath)
	if err != nil {
		return fmt.Errorf("error read file: %v", err)
	}

	// parse version from file path
	parsedVerSegments, err := parseVersionStrToSegments(strings.TrimRight(string(str), "\r\n"))
	if err != nil {
		return err
	}

	// parse expected version
	expectedVersionSegments, err := parseVersionStrToSegments(expectedVersionStr)
	if err != nil {
		return err
	}

	// We only compare the major and minor version
	if expectedVersionSegments[0] == parsedVerSegments[0] && expectedVersionSegments[1] == parsedVerSegments[1] {
		return nil
	}

	return fmt.Errorf("unmatched version: want %v, got %v", expectedVersionSegments[:2], parsedVerSegments[:2])
}

func compareConsulVersionInPath(expectedVersionStr string) error {
	cmd := exec.Command("consul", "version", "-format=json")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	cmd.Wait()
	type consulVersion struct {
		Version string
	}
	v := consulVersion{}
	if err := json.Unmarshal(stdout.Bytes(), &v); err != nil {
		return err
	}
	parsed, err := version.NewVersion(v.Version)
	if err != nil {
		return err
	}

	parsedVersionSegments := parsed.Segments()

	expectedVersionSegments, err := parseVersionStrToSegments(expectedVersionStr)
	if err != nil {
		return fmt.Errorf("error parse version to segments: %s", err)
	}

	// We only compare the major and minor version
	if expectedVersionSegments[0] == parsedVersionSegments[0] && expectedVersionSegments[1] == parsedVersionSegments[1] {
		return nil
	}
	return fmt.Errorf("unmatched version: want %v, got %v", expectedVersionSegments[:2], parsedVersionSegments[:2])
}

// parseVersionStrToSegments parse version string into a slice of numbers
func parseVersionStrToSegments(versionStr string) ([]int, error) {
	ver, err := version.NewVersion(versionStr)
	if err != nil {
		return nil, fmt.Errorf("error parsing version string %s: %v", ver, err)
	}
	segment := ver.Segments()
	// assume version has at least major and minor version
	if len(segment) < 2 {
		return nil, fmt.Errorf("invalid version string format: %s", ver)
	}
	return segment, nil
}

`
