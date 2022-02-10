//go:build consulent
// +build consulent

package kubeauth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/hashicorp/consul-net-rpc/go-msgpack/codec"
	"github.com/hashicorp/consul/agent/consul/authmethod"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	"github.com/stretchr/testify/require"
)

func TestStructs_ACLAuthMethod_Kubernetes_MsgpackEncodeDecode_Enterprise(t *testing.T) {
	in := &structs.ACLAuthMethod{
		Name:        "k8s",
		Type:        "kubernetes",
		Description: "k00b",
		Config: map[string]interface{}{
			"Host":                  "https://kube.api.internal:8443",
			"CACert":                "<my garbage ca cert>",
			"ServiceAccountJWT":     "my.fake.jwt",
			"MapNamespaces":         true,
			"ConsulNamespacePrefix": "k8s",
			"ConsulNamespaceOverrides": map[string]string{
				"alpha": "omega",
			},
		},
		RaftIndex: structs.RaftIndex{
			CreateIndex: 5,
			ModifyIndex: 99,
		},
	}

	expectConfig := &Config{
		Host:              "https://kube.api.internal:8443",
		CACert:            "<my garbage ca cert>",
		ServiceAccountJWT: "my.fake.jwt",
		enterpriseConfig: enterpriseConfig{
			MapNamespaces:         true,
			ConsulNamespacePrefix: "k8s",
			ConsulNamespaceOverrides: map[string]string{
				"alpha": "omega",
			},
		},
	}

	var (
		// This is the common configuration pre-1.7.0
		handle1 = structs.TestingOldPre1dot7MsgpackHandle
		// This is the common configuration post-1.7.0
		handle2 = structs.MsgpackHandle
	)

	decoderCase := func(t *testing.T, encHandle, decHandle *codec.MsgpackHandle) {
		t.Helper()

		var buf bytes.Buffer
		enc := codec.NewEncoder(&buf, encHandle)
		require.NoError(t, enc.Encode(in))

		out := &structs.ACLAuthMethod{}
		dec := codec.NewDecoder(&buf, decHandle)
		require.NoError(t, dec.Decode(out))

		var config Config
		require.NoError(t, authmethod.ParseConfig(in.Config, &config))

		out.Config = in.Config // no longer care about how this field decoded
		require.Equal(t, in, out)
		require.Equal(t, expectConfig, &config)
		// TODO: verify json?
	}

	t.Run("old encoder and old decoder", func(t *testing.T) {
		decoderCase(t, handle1, handle1)
	})
	t.Run("old encoder and new decoder", func(t *testing.T) {
		decoderCase(t, handle1, handle2)
	})
	t.Run("new encoder and old decoder", func(t *testing.T) {
		decoderCase(t, handle2, handle1)
	})
	t.Run("new encoder and new decoder", func(t *testing.T) {
		decoderCase(t, handle2, handle2)
	})
}

func TestValidateLogin_Enterprise(t *testing.T) {
	type tcase struct {
		k8sNamespace      string
		mapNamespaces     bool
		namespacePrefix   string
		namespaceMapping  map[string]string
		expectedNamespace string
	}

	cases := map[string]tcase{
		"no-mapping": {
			k8sNamespace:      "foo",
			mapNamespaces:     false,
			expectedNamespace: "",
		},
		"direct-mapping": {
			k8sNamespace:      "foo",
			mapNamespaces:     true,
			expectedNamespace: "foo",
		},
		"prefixed-mapping": {
			k8sNamespace:      "foo",
			mapNamespaces:     true,
			namespacePrefix:   "k8s-",
			expectedNamespace: "k8s-foo",
		},
		"override": {
			k8sNamespace:  "foo",
			mapNamespaces: true,
			// the prefix should be ignored
			namespacePrefix: "k8s-",
			namespaceMapping: map[string]string{
				"foo": "bar",
			},
			expectedNamespace: "bar",
		},
		"ignore-mapping": {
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

			identity, err := validator.ValidateLogin(context.Background(), goodJWT_B)
			require.NoError(t, err)
			require.NotNil(t, identity)
			if testCase.expectedNamespace != "" {
				require.Equal(t, testCase.expectedNamespace, identity.Namespace)
			} else {
				require.Nil(t, identity.EnterpriseMeta)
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
