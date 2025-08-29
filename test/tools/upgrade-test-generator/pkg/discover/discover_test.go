package discover_test

import (
	"os"
	"testing"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/test/tools/upgrade-test-generator/pkg/common"
	"github.com/hashicorp/consul/test/tools/upgrade-test-generator/pkg/discover"
	"github.com/hashicorp/consul/test/tools/upgrade-test-generator/pkg/marker"
)

func Test_FindTestFiles(t *testing.T) {
	consulDir := "../../testdata"

	codeStore, err := common.LoadAllCodeStateStore(consulDir)
	require.NoError(t, err)

	defs, err := discover.FindTestFiles(codeStore, common.UnitTestKindTestServer)
	require.NoError(t, err)
	assert.Len(t, defs, 40) // there are 40 discovered test definitions from the code in testdata
}

func Test_FindMarkers(t *testing.T) {
	healthTestFile := "../../testdata/api/health_test.go"

	src, err := os.ReadFile(healthTestFile)
	require.NoErrorf(t, err, "error reading file %s", healthTestFile)

	f, err := decorator.Parse(src)
	require.NoErrorf(t, err, "error parsing test file %s", healthTestFile)

	// the test function that we have a marker on is TestAPI_HealthState which is the 15th declaration statement in the file
	funcDecl := f.Decls[15].(*dst.FuncDecl)

	// sanity check that we have the right function
	assert.Equal(t, funcDecl.Name.Name, "TestAPI_HealthState")

	ms := discover.FindMarkers(funcDecl)
	assert.Len(t, ms, 1)
	m0 := ms[0].(*marker.PostUpgradeAssertion)
	assert.Equal(t, marker.NamePostUpgradeAssertion, m0.Name())
	assert.IsType(t, ms[0].Node(), &dst.AssignStmt{})

	stmt := ms[0].Node().(*dst.AssignStmt)
	assert.Equal(t, stmt.Lhs[0].(*dst.Ident).Name, "doAssertion")
	assert.IsType(t, stmt.Rhs[0], &dst.FuncLit{})
}
