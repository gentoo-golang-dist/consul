// +build consulent

package kubeauth

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/stretchr/testify/require"
)

func TestValidateLogin_Enterprise(t *testing.T) {
	type tcase struct {
		k8sNamespace      string
		mapNamespaces     bool
		namespacePrefix   string
		namespaceMapping  map[string]string
		expectedNamespace string
	}

	cases := map[string]tcase{
		"no-mapping": tcase{
			k8sNamespace:      "foo",
			mapNamespaces:     false,
			expectedNamespace: "",
		},
		"direct-mapping": tcase{
			k8sNamespace:      "foo",
			mapNamespaces:     true,
			expectedNamespace: "foo",
		},
		"prefixed-mapping": tcase{
			k8sNamespace:      "foo",
			mapNamespaces:     true,
			namespacePrefix:   "k8s-",
			expectedNamespace: "k8s-foo",
		},
		"override": tcase{
			k8sNamespace:  "foo",
			mapNamespaces: true,
			// the prefix should be ignored
			namespacePrefix: "k8s-",
			namespaceMapping: map[string]string{
				"foo": "bar",
			},
			expectedNamespace: "bar",
		},
		"ignore-mapping": tcase{
			k8sNamespace:  "foo",
			mapNamespaces: true,
			// the prefix should be ignored
			namespacePrefix: "k8s-",
			// mapping to "" means to not provide any explicit namespace
			namespaceMapping: map[string]string{
				"foo": "",
			},
			expectedNamespace: "",
		},
	}

	testSrv := StartTestAPIServer(t)
	defer testSrv.Stop()
	testSrv.AuthorizeJWT(goodJWT_A)

	for testName, testCase := range cases {
		t.Run(testName, func(t *testing.T) {
			testSrv.SetAllowedServiceAccount(
				testCase.k8sNamespace,
				"demo",
				"76091af4-4b56-11e9-ac4b-708b11801cbe",
				"",
				goodJWT_B,
			)

			method := &structs.ACLAuthMethod{
				Name:        "test-k8s",
				Description: "k8s test",
				Type:        "kubernetes",
				Config: map[string]interface{}{
					"Host":                     testSrv.Addr(),
					"CACert":                   testSrv.CACert(),
					"ServiceAccountJWT":        goodJWT_A,
					"MapNamespaces":            testCase.mapNamespaces,
					"ConsulNamespacePrefix":    testCase.namespacePrefix,
					"ConsulNamespaceOverrides": testCase.namespaceMapping,
				},
			}

			validator, err := NewValidator(method)
			require.NoError(t, err)

			_, entMeta, err := validator.ValidateLogin(goodJWT_B)
			require.NoError(t, err)
			if testCase.expectedNamespace != "" {
				require.Equal(t, testCase.expectedNamespace, entMeta.Namespace)
			} else {
				require.Nil(t, entMeta)
			}
		})
	}
}

func TestK8SAuthConfig_JSONParse(t *testing.T) {
	input := `{
		"Host": "test:443",
		"MapNamespaces": true,
		"ConsulNamespaceOverrides": {"foo": "bar"}
	}`

	var out Config

	require.NoError(t, lib.UnmarshalJSON([]byte(input), &out))
	require.True(t, out.enterpriseConfig.MapNamespaces)
	require.Equal(t, map[string]string{"foo": "bar"}, out.enterpriseConfig.ConsulNamespaceOverrides)

	reqInput := fmt.Sprintf(`{"Name": "test-k8s", "Type": "kubernetes", "Config": %s}`, input)

	var method structs.ACLAuthMethod

	require.NoError(t, lib.UnmarshalJSON([]byte(reqInput), &method))
	require.Equal(t, true, method.Config["MapNamespaces"])
	require.Equal(t, map[string]interface{}{"foo": "bar"}, method.Config["ConsulNamespaceOverrides"])
}

func TestK8sAuthConfig_JSONMarshalAfterMsgPack(t *testing.T) {
	// originally I ran into a bug where the JSON encoder was attempting to encode the ConsulNamespaceOverrides
	// map and couldn't because after msgpack decoding the concrete type was a map[interface{}]interface{} instead
	// of a map[string]interface{}. The solution to this problem was to call lib.MapWalk on the Config of an AuthMethod
	// during the msgpack decoding. This test ensures that that behavior works.

	method := structs.ACLAuthMethod{
		Name: "test",
		Type: "kubernetes",
		Config: map[string]interface{}{
			"MapNamespaces": true,
			"ConsulNamespaceOverrides": map[string]string{
				"foo": "bar",
			},
		},
	}

	// msgpack encode the data
	data, err := structs.Encode(structs.MessageType(0), &method)
	require.NoError(t, err)

	var out structs.ACLAuthMethod
	// decode the data
	require.NoError(t, structs.Decode(data[1:], &out))
	require.Equal(t, map[string]interface{}{"foo": "bar"}, out.Config["ConsulNamespaceOverrides"])

	// ensure its json marshallable
	_, err = json.Marshal(&out)
	require.NoError(t, err)
}
