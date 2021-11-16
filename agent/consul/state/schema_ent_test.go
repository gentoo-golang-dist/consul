//go:build consulent
// +build consulent

package state

func addEnterpriseIndexerTestCases(testcases map[string]func() map[string]indexerTestCase) {
	testcases[tableNamespace] = testIndexerTableNamespace
	testcases[tableNamespaceDeletions] = testIndexerTableNamespaceDeletions
	// TODO(partitions): add partitions table tests here
}
