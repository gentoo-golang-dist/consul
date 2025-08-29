package translate

import "github.com/dave/dst"

// UnitTestToUpgradeTest generates a new test AST node that contains the test case as translated
// to an upgrade tests For now, we are stubbing this by returning the original test case.
// TODO: implement the actual translation
func UnitTestToUpgradeTest(input dst.Node) (output dst.Node) {
	return input
}
