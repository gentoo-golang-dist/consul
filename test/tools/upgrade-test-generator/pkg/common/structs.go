package common

import "github.com/dave/dst"

// UnitTestKind is the type of unit test; currently the supported
// type is “TestServer”, “TestAgent”
type UnitTestKind int

const (
	UnitTestKindTestServer = iota
	UnitTestKindTestAgent
)

// UnitTestServerConfigKind is the way how unit test sets up a consul
// server
type UnitTestServerConfigKind int

const (
	UnitTestServerConfigDefault = iota
	UnitTestServerConfigMakeACLClient
)

func (u UnitTestKind) String() string {
	return [...]string{"TestServer", "TestAgent"}[u]
}

// SeedFunctions returns the function name as seed words to be searched
func (u UnitTestKind) SeedFunctions() []string {
	switch u {
	case UnitTestKindTestServer:
		return []string{"testutil.NewTestServerConfigT"}
	case UnitTestKindTestAgent:
		return []string{"to be implemented"}
	}

	return []string{"unsupported"}
}

// FuncDefinition represents function definition, e.g., Test_HealthAPI or NewAgent()
type FuncDefinition struct {
	// Function name
	Name string
	// FileName (full path) of the file containing this function
	FileName string
	// PackageName is the name of the package containing this function
	PackageName string
	// NameFileName combines Name and Filename and is unique
	NameFileName string
	// Reserved for future use
	Kind UnitTestKind
	// RootdstAstNode is the root ast node of this function
	RootAstNode *dst.FuncDecl
	// CallExprs is the list of functions called by this function
	CallExprs []string
	// IsTestFunction uses the following heuristic to determinte if a function is
	// a Go test function: 1. prefix has "Test"; 2 parameter list contains "t"
	IsTestFunction bool
	// ToConvert indicates if the test cases need to be converted to upgrade test
	ToConvert bool

	// ServerConfig indicates how the unit test sets up the server
	ServerConfig UnitTestServerConfigKind
}

// Clone returns a copy of the FuncDefinition
func (p *FuncDefinition) Clone() *FuncDefinition {
	newP := &FuncDefinition{
		Name:         p.Name,
		FileName:     p.FileName,
		PackageName:  p.PackageName,
		NameFileName: p.NameFileName,
		RootAstNode:  p.RootAstNode,
	}
	newP.CallExprs = make([]string, len(p.CallExprs))
	copy(newP.CallExprs, p.CallExprs)
	return newP
}

// GetUnitTestServerConfigKind returns the UnitTestServerConfigKind based on the
// the funcName. if funcName is not found, use the default one
// UnitTestServerConfigDefault
func GetUnitTestServerConfigKind(funcName string) UnitTestServerConfigKind {
	switch funcName {
	case "makeACLClient":
		return UnitTestServerConfigMakeACLClient
	}

	return UnitTestServerConfigDefault
}

// GetConfig returns a customized consul-container config string based
// on the UnitTestServerConfigKind
func (u UnitTestServerConfigKind) GetConfig() string {
	ret := `nodeName: nodeName,
	nodeID: nodeID,
	externalDataDir: filepath.Join(dataDir, "data"),
	`
	switch u {
	case UnitTestServerConfigMakeACLClient:
		ret += `ACLEnabled: true,
		TokenBootstrap: "root",`
	}
	return ret
}
