package marker

import (
	"testing"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_KindFromComment(t *testing.T) {
	asSingleLineComment := func(m string) string {
		return "// " + m
	}
	asMultiLineComment := func(m string) string {
		return `/*
` + m + `
*/`
	}

	t.Run("not a marker", func(t *testing.T) {
		assert.Equal(t, KindInvalid, KindFromComment(asSingleLineComment("not-a-marker")))
		assert.Equal(t, KindInvalid, KindFromComment(asMultiLineComment("not-a-marker")))
	})

	t.Run("invalid marker", func(t *testing.T) {
		assert.Equal(t, KindInvalid, KindFromComment(asSingleLineComment(Prefix+"not-a-marker")))
		assert.Equal(t, KindInvalid, KindFromComment(asMultiLineComment(Prefix+"not-a-marker")))
	})

	t.Run("valid post-upgrade assertion marker", func(t *testing.T) {
		assert.Equal(t, KindPostUpgradeAssertion, KindFromComment(asSingleLineComment(Prefix+NamePostUpgradeAssertion)))
		assert.Equal(t, KindPostUpgradeAssertion, KindFromComment(asMultiLineComment(Prefix+NamePostUpgradeAssertion)))
	})
}

func Test_FromNode(t *testing.T) {
	t.Run("no markers", func(t *testing.T) {
		src := `
package foo

func foo() bool {
	// comment, not a marker
	a := false
	if a { return false }
	return true
}`
		n, err := decorator.Parse(src)
		require.NoErrorf(t, err, "error parsing source for 'no markers' case: %v", err)
		assert.Len(t, n.Decls, 1)
		assert.Len(t, FromNode(n.Decls[0]), 0)
	})

	t.Run("unknown marker", func(t *testing.T) {
		src := `
package foo

func foo() bool {
    // +upgrade-test-generator:unknown-marker
	a := false
	if a { return false }
	return true
}`
		n, err := decorator.Parse(src)
		require.NoErrorf(t, err, "error parsing source for 'no markers' case: %v", err)
		assert.Len(t, n.Decls, 1)
		assert.Len(t, FromNode(n.Decls[0]), 0)
	})

	t.Run("marker before", func(t *testing.T) {
		src := `
package foo

func foo() bool {
	// comment, not a marker
	a := false
	if a { return false }

    // +upgrade-test-generator:post-upgrade-assertion
    s := func() {}

	return true
}`
		n, err := decorator.Parse(src)
		require.NoErrorf(t, err, "error parsing source for 'marker before' case: %v", err)

		// will panic if src not structured correctly, node should be 3rd statement
		funcDecl := n.Decls[0].(*dst.FuncDecl).Body.List[2]

		ms := FromNode(funcDecl)
		assert.Len(t, ms, 1)
		assert.Equal(t, NamePostUpgradeAssertion, ms[0].String())
	})

	t.Run("marker after", func(t *testing.T) {
		src := `
package foo

func foo() bool {
	// comment, not a marker
	a := false
	if a { return false }

    s := func() {} // +upgrade-test-generator:post-upgrade-assertion

	return true
}`
		n, err := decorator.Parse(src)
		require.NoErrorf(t, err, "error parsing source for 'marker after' case: %v", err)

		// will panic if src not structured correctly, node should be 3rd statement
		funcDecl := n.Decls[0].(*dst.FuncDecl).Body.List[2]

		ms := FromNode(funcDecl)
		assert.Len(t, ms, 1)
		assert.Equal(t, NamePostUpgradeAssertion, ms[0].String())
	})

	t.Run("multiple markers", func(t *testing.T) {
		src := `
package foo

func foo() bool {
	// comment, not a marker
	a := false
	if a { return false }

    // +upgrade-test-generator:post-upgrade-assertion
    // +upgrade-test-generator:post-upgrade-assertion
    s := func() {} // +upgrade-test-generator:post-upgrade-assertion

	return true
}`
		n, err := decorator.Parse(src)
		require.NoErrorf(t, err, "error parsing source for 'marker multiple' case: %v", err)

		// will panic if src not structured correctly, node should be 3rd statement
		funcDecl := n.Decls[0].(*dst.FuncDecl).Body.List[2]

		ms := FromNode(funcDecl)
		assert.Len(t, ms, 3)
		for _, m := range ms {
			assert.Equal(t, NamePostUpgradeAssertion, m.String())
		}
	})
}

func TestPostUpgradeAssertion_Assign(t *testing.T) {
	t.Run("nil", func(t *testing.T) {
		m := &PostUpgradeAssertion{}
		mutated, err := m.Assign(nil)
		assert.Error(t, err)
		assert.False(t, mutated)
	})

	t.Run("invalid statement", func(t *testing.T) {
		m := &PostUpgradeAssertion{}
		mutated, err := m.Assign((&dst.BlockStmt{}))
		assert.Error(t, err)
		assert.False(t, mutated)
	})

	t.Run("nil func literal", func(t *testing.T) {
		m := &PostUpgradeAssertion{}
		mutated, err := m.Assign((&dst.AssignStmt{}))
		assert.Error(t, err)
		assert.False(t, mutated)
	})

	t.Run("valid", func(t *testing.T) {
		src := `
package foo

func foo() bool {
	// comment, not a marker
	a := false
	if a { return false }

    // +upgrade-test-generator:post-upgrade-assertion
    s := func() {
		println("hello")
	}

	return true
}

func bar() {
	a := func() {}
}

`
		n, err := decorator.Parse(src)
		require.NoErrorf(t, err, "error parsing source for 'marker before' case: %v", err)

		// will panic if src not structured correctly, node should be 3rd statement
		funcDecl := n.Decls[0].(*dst.FuncDecl).Body.List[2]

		ms := FromNode(funcDecl)
		assert.Len(t, ms, 1)
		assert.Equal(t, NamePostUpgradeAssertion, ms[0].String())

		assert.IsType(t, &PostUpgradeAssertion{}, ms[0])
		m := ms[0].(*PostUpgradeAssertion)

		assignStmt := n.Decls[1].(*dst.FuncDecl).Body.List[0].(*dst.AssignStmt)
		assert.Len(t, assignStmt.Rhs, 1)
		assert.Len(t, assignStmt.Rhs[0].(*dst.FuncLit).Body.List, 0)
		mutated, err := m.Assign(assignStmt)
		assert.NoError(t, err)
		assert.False(t, mutated)
		assert.Len(t, assignStmt.Rhs, 1)
		assert.Len(t, assignStmt.Rhs[0].(*dst.FuncLit).Body.List, 1)

	})
}

func TestPostUpgradeAssertion_Assign_Mutate(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		src := `
package foo

func TestAPI_HealthService_SingleTag(t *testing.T) {
	t.Parallel()
	require.NoError(t, agent.ServiceRegister(reg))

	// +upgrade-test-generator:post-upgrade-assertion
	doAssertion := func(t *testing.T, c *Client) {
		health := c.Health()
		retry.Run(t, func(r *retry.R) {
			services, meta, err := health.Service("foo", "bar", true, nil)
		})
	}
	doAssertion(t, c)
}

func bar() {
	a := func() {}
}

`
		n, err := decorator.Parse(src)
		require.NoErrorf(t, err, "error parsing source for 'marker before' case: %v", err)

		// will panic if src not structured correctly, node should be 3rd statement
		funcDecl := n.Decls[0].(*dst.FuncDecl).Body.List[2]

		ms := FromNode(funcDecl)
		assert.Len(t, ms, 1)
		assert.Equal(t, NamePostUpgradeAssertion, ms[0].String())

		assert.IsType(t, &PostUpgradeAssertion{}, ms[0])
		m := ms[0].(*PostUpgradeAssertion)

		assignStmt := n.Decls[1].(*dst.FuncDecl).Body.List[0].(*dst.AssignStmt)
		assert.Len(t, assignStmt.Rhs, 1)
		assert.Len(t, assignStmt.Rhs[0].(*dst.FuncLit).Body.List, 0)
		mutated, err := m.Assign(assignStmt)
		assert.NoError(t, err)
		assert.True(t, mutated)
		assert.Len(t, assignStmt.Rhs, 1)
		assert.Len(t, assignStmt.Rhs[0].(*dst.FuncLit).Body.List, 2)
	})
}

func TestPostUpgradeAssertion_doMutateSelector(t *testing.T) {
	src := `
	package foo
	func bar() {
		services, meta, err := health.Service("foo", "bar", true, nil)
	}
	`

	n, err := decorator.Parse(src)
	require.NoError(t, err)

	callExpr := n.Decls[0].(*dst.FuncDecl).Body.List[0].(*dst.AssignStmt).Rhs[0].(*dst.CallExpr)
	mutated := doMutateCallExprSelector(callExpr)
	require.True(t, mutated)

	// We expect that doMutateSelector mutates the arguments in health.Service
	require.Equal(t, "false", callExpr.Args[2].(*dst.Ident).Name)
}
