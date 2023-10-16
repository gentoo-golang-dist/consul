package common

import (
	"path/filepath"
	"testing"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/stretchr/testify/require"
)

func TestLoadAllCodeStateStore(t *testing.T) {
	consulDir := "../../testdata"
	codeStore, err := LoadAllCodeStateStore(consulDir)
	require.NoError(t, err)

	// Create read-only transaction
	txn := codeStore.Txn(false)
	defer txn.Abort()

	// Verify all Test_ function are identified
	it, err := txn.Get(TableAllFuncNodes, "is_test_function", true)
	require.NoError(t, err)
	count := 0
	for obj := it.Next(); obj != nil; obj = it.Next() {
		count++
	}
	require.Equal(t, 110, count)

	// Lookup for all callers to "makeClientWithoutConnect"
	searchFunc := func(funcName string) int {
		it, err := txn.Get(TableAllFuncNodes, "call_exprs", funcName)
		if err != nil {
			panic(err)
		}
		count := 0
		for obj := it.Next(); obj != nil; obj = it.Next() {
			p := obj.(*FuncDefinition)
			t.Logf("  %s: %s\n", p.Name, p.NameFileName)
			count++
		}
		return count
	}

	var ret int

	ret = searchFunc("makeClientWithoutConnect")
	require.Equal(t, 15, ret)

	ret = searchFunc("testutil.NewTestServerConfigT")
	require.Equal(t, 3, ret)

	ret = searchFunc("makeClientWithConfig")
	// 11 callers that are test functions, there is one test that calls it twice and there are 5 helpers that call it
	// when you grep for makeClientWithConfig, you get 17 results, subtract the function definition and the test that
	// calls it twice gives you 15.
	require.Equal(t, 15, ret)
}

func Test_SkipDirectory(t *testing.T) {
	consulDir := "/github.com/hashicorp/consul-enterprise/"

	for i, dir := range skippedDirectories {
		skippedDirectories[i] = filepath.Join(consulDir, dir) + "/"
	}

	require.True(t, skipFile(skippedDirectories, "/github.com/hashicorp/consul-enterprise/test/main.go"))
	require.False(t, skipFile(skippedDirectories, "/github.com/hashicorp/consul-enterprise/test-node/main.go"))
	require.True(t, skipFile(skippedDirectories, "/github.com/hashicorp/consul-enterprise/test/tools/upgrade-test-generator/testdata/api/api_test.go"))
}

func Test_getCallName(t *testing.T) {
	src := `package main

import "fmt"

type A struct {
	foo string
	b B
}

func (a *A) getBar() string {
	return a.b.getBar()
}

func NewA() *A {
	return &A{foo: "foo", b: B{bar: "bar"}}
}

type B struct {
	bar string
}

func (b *B) getBar() string {
	return b.bar
}

func getBar() string {
	return "bar"
}

func main() {
	a := A{foo: "foo", b: B{bar: "bar"}}
	bar1 := a.b.getBar()
	bar2 := a.getBar()
	bar3 := getBar()
	bar4 := A{}.getBar()
	bar5 := NewA().getBar()
	bar6 := NewA().b.getBar()
	fmt.Println("Hello, playground", bar1, bar2, bar3)
}
`

	n, err := decorator.Parse(src)
	require.NoErrorf(t, err, "error parsing source for: %s", err)

	m := n.Decls[7].(*dst.FuncDecl)
	call1 := m.Body.List[1].(*dst.AssignStmt).Rhs[0].(*dst.CallExpr)
	require.Equal(t, "a.b.getBar", GetCallName(call1))
	call2 := m.Body.List[2].(*dst.AssignStmt).Rhs[0].(*dst.CallExpr)
	require.Equal(t, "a.getBar", GetCallName(call2))
	call3 := m.Body.List[3].(*dst.AssignStmt).Rhs[0].(*dst.CallExpr)
	require.Equal(t, "getBar", GetCallName(call3))
	call4 := m.Body.List[4].(*dst.AssignStmt).Rhs[0].(*dst.CallExpr)
	require.Equal(t, "A.getBar", GetCallName(call4))
	call5 := m.Body.List[5].(*dst.AssignStmt).Rhs[0].(*dst.CallExpr)
	require.Equal(t, "NewA.getBar", GetCallName(call5))
	call6 := m.Body.List[6].(*dst.AssignStmt).Rhs[0].(*dst.CallExpr)
	require.Equal(t, "NewA.b.getBar", GetCallName(call6))
}
