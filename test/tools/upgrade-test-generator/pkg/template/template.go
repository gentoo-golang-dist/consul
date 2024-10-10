package template

import (
	"io"
	gotemplate "text/template"
)

// this must match what is in the rendered template, it is used to find the post-upgrade assertion placeholder
// so that it can be replaced with a block from an annotation
const PostUpgradeAssertionIdentifier = "postUpgradeAssertion"

// excludedTestNames contains a list of test cases to be skipped due to certain constraints
// Test cases will be removed from the list, when we implement more features in the future.
var excludedTestNames = map[string]struct{}{
	"TestAPI_AgentLeave":                                  {},
	"TestAPI_ACLBootstrap":                                {},
	"TestAPI_Peering_ACLDeny":                             {},
	"TestAPI_Peering_GenerateToken_Read_Establish_Delete": {},
	"TestAPI_AgentMembersOpts":                            {},
	"TestAPI_ClientTLSOptions":                            {},
	"TestAPI_ClientAcquireRelease_Partitioned":            {},
}

var (
	funcsTemplate              = gotemplate.Must(gotemplate.New("").Parse(funcsTemplateSource))
	apiPackageTemplate         = gotemplate.Must(gotemplate.New("").Parse(apiPackageTemplateSource))
	apiPackageTestCaseTemplate = gotemplate.Must(gotemplate.New("").Parse(apiPackageTestCaseTemplateSource))
)

// FuncsTemplateData is the data used to render the funcs template
type FuncsTemplateData struct {
	// PackageName is package name for the file being generated
	PackageName string
}

// FuncsTemplate executes the funcsTemplate writing to wr using the data given.
// The function will return an error if the template cannot be executed.
func FuncsTemplate(wr io.Writer, data *FuncsTemplateData) error {
	return funcsTemplate.Execute(wr, data)
}

// APIPackageTemplateData is the data used to render the API package template
type APIPackageTemplateData struct {
	// PackagePath is the path of the package containing the unit test being converted.
	// This is the suffix to the package name used in the call to go test (eg api/watch). The prefix
	// is always github.com/hashicorp/consul/.
	PackagePath string
	// PackageName is package name for the file being generated
	PackageName string
	// TestCases are all of the rendered API package test cases
	TestCases []string
}

// APIPackageTemplate executes the apiPackageTemplate writing to wr using the data given.
// The function will return an error if the template cannot be executed.
func APIPackageTemplate(wr io.Writer, data *APIPackageTemplateData) error {
	return apiPackageTemplate.Execute(wr, data)
}

// APIPackageTestCaseTemplateData is the data used to render the API package test case template
type APIPackageTestCaseTemplateData struct {
	// TestName is the name of the test case
	TestName string
	// PackagePath is the path of the package containing the unit test being converted.
	// This is the suffix to the package name used in the call to go test (eg api/watch). The prefix
	// is always github.com/hashicorp/consul/.
	PackagePath string
	// PackageName is package name for the file being generated
	PackageName string
	// ServerConfig is the agent configuration passed from unit test
	ServerConfig string
	// IsExcluded indicates if the test should be skipped due to certain constraints
	IsExcluded bool
}

// APIPackageTestCaseTemplate executes the apiPackageTestCaseTemplate writing to wr using the data given.
// The function will return an error if the template cannot be executed.
func APIPackageTestCaseTemplate(wr io.Writer, data *APIPackageTestCaseTemplateData) error {
	return apiPackageTestCaseTemplate.Execute(wr, data)
}

// IsExclude returns true if the test is excluded from upgrade test due to some contraints
func IsExcluded(testName string) bool {
	if _, ok := excludedTestNames[testName]; ok {
		return true
	}
	return false
}
