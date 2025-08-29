package template

var apiPackageTemplateSource = `
package {{.PackageName}}

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/go-uuid"
	"github.com/stretchr/testify/require"
)

{{range .TestCases}}
{{.}}

{{end}}
`
var apiPackageTestCaseTemplateSource = `
func {{.TestName}}_generated(t *testing.T) {
	{{if .IsExcluded}}
		t.Skip("Skipping testing")
	{{end}}
	t.Parallel()
	testPackagePath := "github.com/hashicorp/consul/{{.PackagePath}}"
	testPackageName := "{{.PackageName}}"
	testCaseName := "{{.TestName}}"

	sourceDir, ok := os.LookupEnv("TEST_CONSUL_SOURCE_DIR")
	if !ok {
		t.Skip("skipping upgrade test: TEST_CONSUL_SOURCE_DIR not set")
		return
	}

	err := compareVersionToVersionFile(utils.LatestVersion, filepath.Join(sourceDir, "version", "VERSION"))
	if err != nil {
		t.Fatalf("error verifying consul version in source directory: %s", err)
	}

	err = compareConsulVersionInPath(utils.LatestVersion)
	if err != nil {
		t.Fatalf("error verifying consul version in PATH: %s", err)
	}

	// generate a temporary data directory to use for the test
	dataDir, err := os.MkdirTemp("", fmt.Sprintf("upgrade-test-data-%s-%s-*", strings.ReplaceAll(testPackageName, "/", "_"), testCaseName))
	if err != nil {
		t.Fatalf("could not create temporary data dir for %s test case: %s", testCaseName, err)
	}
	t.Logf("consul data dir: path=%s", dataDir)

	// switch to the source directory so that the tests can be run in the correct context
	if err := os.Chdir(sourceDir); err != nil {
		t.Fatalf("could not change directory to %s: %s", sourceDir, err)
	}

	// generate a unique node ID for the test, we need to use this so that Consul doesn't try to
	// create a new node.
	nodeID, err := uuid.GenerateUUID()
	if err != nil {
		t.Fatalf("could not generate node ID: %s", err)
	}
	// do the same thing for node name so that we don't have container name collisions
	nodeName, err := uuid.GenerateUUID()
	if err != nil {
		t.Fatalf("could not generate node name: %s", err)
	}

	// setup args for go test, we need to add the -tags flag if it is set so that Enterprise is happy
	args := []string{"test"}
	gotags := os.Getenv("GOTAGS")
	if gotags != "" {
		args = append(args, "-tags", gotags)
	}
	args = append(args, "-run", "^"+testCaseName+"$", "-v", testPackagePath)

	// setup environment variables for go test:
	// - set the data directory for Consul so that we capture the persistent data created by the test
	// - set TEST_NOCLEANUP so the persistent data is not deleted after the test is run
	// - set TEST_NODE_ID so that Consul doesn't try to create a new node
	env := append(
		// we must use the base environment here to inherit Go's environment variables
		os.Environ(),
		"TEST_TMP_DIR=" + dataDir,
		"TEST_NOCLEANUP=true",
		"TEST_SAVE_SNAPSHOT=true",
		"TEST_NODE_ID=" + nodeID,
	)

	t.Logf("[os/exec]: Executing command: go %v\n", args)
	cmd := exec.Command("go", args...)
	cmd.Env = env
    cmd.Stdout = os.Stdout
    cmd.Stderr = os.Stderr

    if err := cmd.Run(); err != nil {
		t.Fatalf("error running test: %v", err)
    }
	t.Log("[os/exec]: go test command exited successfully")

	if _, err := os.Stat(filepath.Join(dataDir, "data")); os.IsNotExist(err) {
		t.Log("Skip due to non-existent state for {{.TestName}}")
		return
	}

	postUpgradeAssertion := func(t *testing.T, c *api.Client) {
		t.Log("No post-upgrade assertions were found for {{.TestName}}")
	}

	// Start new consul with nodeID, nodeName, and dataDir
	startConsul(t, agentConfig{
		{{.ServerConfig}}
		},
		postUpgradeAssertion)
}
`
