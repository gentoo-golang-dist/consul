// +build ent

package sentinel

import (
	"log"
	"os"
	"testing"
)

func TestServiceRegistrationRules(t *testing.T) {
	logger := log.New(os.Stderr, "", log.LstdFlags)
	sentinel := New(logger)
	enforcementLevel := "hard-mandatory"

	tests := []struct {
		policy         string
		injectedData   map[string]interface{}
		desc           string
		expectedResult bool
	}{
		{
			policy:         "\nimport \"strings\" \n main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:           "Must end with svc",
			expectedResult: false,
			injectedData: map[string]interface{}{
				"service":        "MyFoo",
				"address":        "21DA:D3:0:2F3B:2AA:FF:FE28:9C5A",
				"port":           8080,
				"node_meta_team": "Team North Pole"},
		},
		{
			policy:         "\nimport \"strings\" \n main = rule { strings.has_suffix(service,\"Svc\")} \n",
			desc:           "Must end with Svc",
			expectedResult: true,
			injectedData: map[string]interface{}{
				"service": "MyFooSvc",
				"address": "21DA:D3:0:2F3B:2AA:FF:FE28:9C5A",
				"port":    8080},
		},
		{
			policy:         "\nimport \"sockaddr\" \n main = rule { sockaddr.is_ipv6(address)} \n",
			desc:           "Must be ipv6 address",
			expectedResult: true,
			injectedData: map[string]interface{}{
				"service": "MyFooSvc",
				"address": "21DA:D3:0:2F3B:2AA:FF:FE28:9C5A",
				"port":    8080},
		},
		{
			policy:         "\nimport \"sockaddr\" \n main = rule { sockaddr.is_ipv4(address)} \n",
			desc:           "Must be ipv4 address",
			expectedResult: false,
			injectedData: map[string]interface{}{
				"service": "MyFooSvc",
				"address": "21DA:D3:0:2F3B:2AA:FF:FE28:9C5A",
				"port":    8080},
		},
		{
			policy:         "\n main = rule { node_meta_team==\"Team North Pole\"} \n",
			desc:           "Meta data 'team' must be 'Team North Pole'",
			expectedResult: true,
			injectedData: map[string]interface{}{
				"service":        "MyFooSvc",
				"address":        "21DA:D3:0:2F3B:2AA:FF:FE28:9C5A",
				"port":           8080,
				"node_meta_team": "Team North Pole"},
		},
		{
			policy:         "\n main = rule { port > 1024 and port < 32768 } \n",
			desc:           "Port number must be in valid range ",
			expectedResult: true,
			injectedData: map[string]interface{}{
				"service":        "MyFooSvc",
				"address":        "21DA:D3:0:2F3B:2AA:FF:FE28:9C5A",
				"port":           8080,
				"node-meta-team": "Team North Pole"},
		},
		{
			policy:         "\n main = rule { port > 1024 and port < 32768 } \n",
			desc:           "Port number must be in valid range ",
			expectedResult: false,
			injectedData: map[string]interface{}{
				"service":        "MyFooSvc",
				"address":        "21DA:D3:0:2F3B:2AA:FF:FE28:9C5A",
				"port":           80,
				"node-meta-team": "Team North Pole"},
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

func TestKVPolicyRules(t *testing.T) {
	logger := log.New(os.Stderr, "", log.LstdFlags)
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
	}

	for _, test := range tests {
		t.Run(test.desc, func(t *testing.T) {
			if want, got := test.expectedResult, sentinel.Execute(test.policy, enforcementLevel, test.injectedData); want != got {
				t.Fatalf("Unexpected sentinel eval result, got %v wanted %v", got, want)
			}
		})
	}

}
