//go:build consulent
// +build consulent

package sentinel

import (
	"testing"

	"github.com/hashicorp/consul/sdk/testutil"
)

func TestSentinelRules(t *testing.T) {
	logger := testutil.Logger(t)
	sentinel := New(logger)
	enforcementLevel := "hard-mandatory"

	tests := []struct {
		policy         string
		injectedData   map[string]interface{}
		desc           string
		expectedResult bool
	}{
		{
			policy:         "\nimport \"strings\" \n main = rule { strings.has_suffix(key,\"Bar\")} \n",
			desc:           "Must end with Bar",
			expectedResult: false,
			injectedData:   map[string]interface{}{"key": "MyTestKey"},
		},
		{
			policy:         "\nimport \"strings\" \n main = rule { strings.has_suffix(key,\"Bar\")} \n",
			desc:           "Must end with Bar",
			expectedResult: true,
			injectedData:   map[string]interface{}{"key": "MyTestKeyBar"},
		},
		{
			policy:         "\nimport \"strings\" \n main = rule { strings.has_prefix(key,\"core\") and !stale} \n",
			desc:           "Don't allow stale reads if key starts with 'core'",
			expectedResult: false,
			injectedData:   map[string]interface{}{"key": "coreKey", "stale": true},
		},
		{
			policy:         "\nimport \"strings\" \n main = rule { strings.has_prefix(key,\"core\") and !stale} \n",
			desc:           "Don't allow stale reads if key starts with 'core'",
			expectedResult: true,
			injectedData:   map[string]interface{}{"key": "coreKey", "stale": false},
		},
		{
			policy:         "\nmain = rule { tags contains \"primary\" } \n",
			desc:           "Tags must contain primary",
			expectedResult: true,
			injectedData:   map[string]interface{}{"tags": []string{"primary"}},
		},
		{
			policy:         "\nmain = rule { tags[\"foo\"] == \"bar\" } \n",
			desc:           "Map entry test",
			expectedResult: true,
			injectedData:   map[string]interface{}{"tags": map[string]string{"foo": "bar"}},
		},
		{
			policy:         "\nimport \"http\" \nmain = rule { true } \n",
			desc:           "HTTP import disabled",
			expectedResult: false,
		},
	}

	for _, test := range tests {
		t.Run(test.desc, func(t *testing.T) {
			if want, got := test.expectedResult, sentinel.Execute(test.policy, enforcementLevel, test.injectedData); want != got {
				t.Fatalf("Unexpected sentinel eval result, got %v wanted %v", got, want)
			}
		})
	}

}
