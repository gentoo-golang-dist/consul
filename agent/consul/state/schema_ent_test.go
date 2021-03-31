// +build consulent

package state

func addEnterpriseIndexerTestCases(testcases map[string]func() map[string]indexerTestCase) {
	testcases[tableNamespace] = testIndexerTableNamespace
	testcases[tableNamespaceDeletions] = testIndexerTableNamespaceDeletions
}
