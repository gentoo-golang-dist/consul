package marker

import (
	"errors"
	"strings"

	"github.com/dave/dst"
	"github.com/dave/dst/dstutil"

	"github.com/hashicorp/consul/test/tools/upgrade-test-generator/pkg/common"
)

type Kind int

const (
	KindInvalid Kind = iota
	KindPostUpgradeAssertion

	Prefix                   = "+upgrade-test-generator:"
	NameInvalid              = "INVALID"
	NamePostUpgradeAssertion = "post-upgrade-assertion"
)

func (k Kind) String() string {
	return [...]string{NameInvalid, NamePostUpgradeAssertion}[k]
}

// KindFromComment attempts to extract a Kind from the given comment string
func KindFromComment(s string) Kind {
	s = trimCommentSymbols(s)
	if !strings.HasPrefix(s, Prefix) {
		return KindInvalid
	}
	// found what looks like a marker
	name := strings.TrimSpace(strings.TrimPrefix(s, Prefix))
	if name == NamePostUpgradeAssertion {
		return KindPostUpgradeAssertion
	}
	// but it isn't
	return KindInvalid
}

// Marker represents a place in a Go source file where a comment has been added to inform
// the code generator of a specific condition for generating code. For example, a comment can be
// added to a function definition or literal to indicate that the function should be used as a post-upgrade
// assertion in the generated code. All markers are of the form:
// +upgrade-test-generator:<marker_name>[:<marker_value>]
// Not all markers have a value. For example, the marker to indicate that a function should be used
// as a post-upgrade assertion would look like:
// +upgrade-test-generator:post-upgrade-assertion
type Marker interface {
	// Name is the canonical name for the marker kind (eg. post-upgrade-assertion).
	Name() string
	// String is the canonical name for the marker instance (eg. assert:foo;bar;baz)
	String() string
	// Node is the dst.Node that the marker is attached to
	Node() dst.Node
}

// FromNode attempts to extract a marker(s) from the given dst.Node. The function returns a slice of markers
// since, technically, a node can have a multi-line comment with multiple markers. It is up to the caller to
// determine what to make of multiple markers.
func FromNode(n dst.Node) []Marker {
	ms := []Marker{}
	decs := n.Decorations()
	// markers can technically appear on the same line as the code they are marking, for example:
	// a := func foo() { // +upgrade-test-generator:post-upgrade-assertion
	// OR
	// func foo() {jun
	// } // +upgrade-test-generator:post-upgrade-assertion
	placesWhereMarkersCanBe := append(decs.Start.All(), decs.End.All()...)
	for _, dec := range placesWhereMarkersCanBe {
		// it's not clear from looking at the dst source whether empty strings are valid
		// decorations, so checking here to avoid odd behavior
		if dec != "" {
			kind := KindFromComment(dec)
			switch kind {
			case KindPostUpgradeAssertion:
				if assignStmt, ok := n.(*dst.AssignStmt); ok {
					ms = append(ms, &PostUpgradeAssertion{assignStmt: assignStmt})
				}
			}
		}
	}
	return ms
}

// trimCommentSymbols removes all the spaces and comment symbols from the text given and returns just the text for that comment
func trimCommentSymbols(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(s, "//"))
	s = strings.TrimSpace(strings.TrimPrefix(s, "/*"))
	s = strings.TrimSpace(strings.TrimSuffix(s, "*/"))
	return s
}

// PostUpgradeAssertion represents a post-upgrade assertion marker. It wraps an individual marker and provides
// functionality specific to post-upgrade assertion-type markers.
type PostUpgradeAssertion struct {
	assignStmt *dst.AssignStmt
}

// Name returns the name of the marker which is always "post-upgrade-assertion" for PostUpgradeAssertion markers
func (p *PostUpgradeAssertion) Name() string {
	return NamePostUpgradeAssertion
}

// Node returns the *dst.AssignStmt for the PostUpgradeAssertion
func (p *PostUpgradeAssertion) Node() dst.Node {
	return p.assignStmt
}

// String returns the string representation of the marker which is always "post-upgrade-assertion" for PostUpgradeAssertion markers
func (p *PostUpgradeAssertion) String() string {
	return p.Name()
}

// Assign assigns the *dst.FuncLit for the PostUpgradeAssertion to assignStmt. This is a helper for use when replacing
// the post-upgrade assertion placeholder from templated code.
// If the stmt is mutated, the return value will be true
func (p *PostUpgradeAssertion) Assign(stmt dst.Stmt) (bool, error) {
	if p.assignStmt == nil {
		return false, errors.New("cannot replace function literal on nil assignment statement")
	}

	assignStmt, ok := stmt.(*dst.AssignStmt)
	if !ok {
		return false, errors.New("must assign to an *dst.AssignStmt")
	}

	mutated, funcLit := p.FuncLit()
	if funcLit == nil {
		return false, errors.New("annotation does not reference function literal")
	}

	// replace the block of the post upgrade assertion placeholder with the block of the function literal

	pua := assignStmt.Rhs[0].(*dst.FuncLit)
	pua.Body = funcLit.Body
	return mutated, nil
}

// FuncLit returns the *dst.FuncLit from the assignment statement for the marker, if it exists. If it does not exist,
// then it is not a valid  post-upgrade assertion marker and should not be used.
// If the FuncLit in p is mutated, the return value will be true
func (p *PostUpgradeAssertion) FuncLit() (bool, *dst.FuncLit) {
	funcLit, ok := p.assignStmt.Rhs[0].(*dst.FuncLit)
	if !ok {
		return false, nil
	}

	mutated := mutate(funcLit)

	return mutated, funcLit
}

func mutate(funcLit *dst.FuncLit) bool {
	mutated := false

	// Walk through all the function calls in funcLit and call mutation function
	// if necessary
	dstutil.Apply(funcLit,
		nil,
		func(c *dstutil.Cursor) bool {
			n := c.Node()
			switch x := n.(type) {
			case *dst.CallExpr:
				if _, ok := x.Fun.(*dst.SelectorExpr); ok {
					m := doMutateCallExprSelector(x)
					// Once mutated = true, we don't update its value any more
					if !mutated {
						mutated = m
					}
				}

				// Placeholder for other mutation methods, e.g., delete the stmt with free
				// variables
			}
			return true
		},
	)
	return mutated
}

// A list of Selector calls that we must mutate due to the limit of the
// generated code
var mutateSelectors = map[string]func(*dst.CallExpr){
	"health.Service": func(callExpr *dst.CallExpr) {
		// change the passingonly to false
		callExpr.Args[2].(*dst.Ident).Name = "false"
	},
	"health.ServiceMultipleTags": func(callExpr *dst.CallExpr) {
		// change the passingonly to false
		callExpr.Args[2].(*dst.Ident).Name = "false"

	},
}

// doMutateSelector mutates the selector in the call expression
func doMutateCallExprSelector(callExpr *dst.CallExpr) bool {
	callName := common.GetCallName(callExpr)

	if _, ok := mutateSelectors[callName]; !ok {
		return false
	}

	mutateSelectors[callName](callExpr)

	return true
}

// IsPostUpgradeAssertionPlaceholder is a predicate helper for determining if the given node matches the
// criteria for being a post-upgrade assertion placeholder. Currently, the criteria is:
// - the node is an *dst.AssignStmt
// - the node has a single *dst.Ident on the left-hand side
// - the node is being assigned to the name given in identName
func IsPostUpgradeAssertionPlaceholder(n dst.Node, identName string) bool {
	if assignStmt, ok := n.(*dst.AssignStmt); ok {
		if lhIdent, ok := assignStmt.Lhs[0].(*dst.Ident); ok {
			return lhIdent.Name == identName
		}
	}
	return false
}
