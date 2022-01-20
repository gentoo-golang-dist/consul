//go:build consulent
// +build consulent

package authmethodcreate

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"

	// activate testing auth method
	_ "github.com/hashicorp/consul/agent/consul/authmethod/testauth"
)

func TestEnterprise_AuthMethodCreateCommand_NamespaceRules(t *testing.T) {
	t.Parallel()

	testDir := testutil.TempDir(t, "acl")
	defer os.RemoveAll(testDir)

	a := agent.NewTestAgent(t, `
	primary_datacenter = "dc1"
	acl {
		enabled = true
		tokens {
			initial_management = "root"
		}
	}`)

	defer a.Shutdown()
	testrpc.WaitForLeader(t, a.RPC, "dc1")
	client := a.Client()

	ns := client.Namespaces()
	if _, _, err := ns.Create(&api.Namespace{Name: "foo"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}

	t.Run("namespace rules only work in the default namespace", func(t *testing.T) {
		name := getTestName(t)
		args := []string{
			"-namespace", "foo",
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-type=testing",
			"-name", name,
			"-namespace-rule-selector", `serviceaccount.name == "admin"`,
			"-namespace-rule-bind-namespace", `fake-${serviceaccount.namespace}`,
		}

		ui := cli.NewMockUi()
		cmd := New(ui)

		code := cmd.Run(args)
		require.Equal(t, code, 1)
		require.Contains(t, ui.ErrorWriter.String(), "NamespaceRules are only allowed in default namespace")
	})

	t.Run("mismatched rule counts 2:1", func(t *testing.T) {
		name := getTestName(t)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-type=testing",
			"-name", name,
			"-namespace-rule-selector", `serviceaccount.name == "admin"`,
			"-namespace-rule-bind-namespace", `fake-${serviceaccount.namespace}`,
			"-namespace-rule-selector", `serviceaccount.name == "bob"`,
		}

		ui := cli.NewMockUi()
		cmd := New(ui)

		code := cmd.Run(args)
		require.Equal(t, code, 1)
		require.Contains(t, ui.ErrorWriter.String(), "'-namespace-rule-selector' and '-namespace-rule-bind-namespace' must come in pairs")
	})

	t.Run("mismatched rule counts 1:2", func(t *testing.T) {
		name := getTestName(t)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-type=testing",
			"-name", name,
			"-namespace-rule-selector", `serviceaccount.name == "admin"`,
			"-namespace-rule-bind-namespace", `fake-${serviceaccount.namespace}`,
			"-namespace-rule-bind-namespace", "other",
		}

		ui := cli.NewMockUi()
		cmd := New(ui)

		code := cmd.Run(args)
		require.Equal(t, code, 1)
		require.Contains(t, ui.ErrorWriter.String(), "'-namespace-rule-selector' and '-namespace-rule-bind-namespace' must come in pairs")
	})

	t.Run("create testing 1 rule", func(t *testing.T) {
		name := getTestName(t)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-type=testing",
			"-name", name,
			"-namespace-rule-selector", `serviceaccount.name == "admin"`,
			"-namespace-rule-bind-namespace", `fake-${serviceaccount.namespace}`,
		}

		ui := cli.NewMockUi()
		cmd := New(ui)

		code := cmd.Run(args)
		require.Equal(t, code, 0)
		require.Empty(t, ui.ErrorWriter.String())

		got := getNamespacedTestMethod(t, client, "", name)
		expect := &api.ACLAuthMethod{
			Name: name,
			Type: "testing",
			NamespaceRules: []*api.ACLAuthMethodNamespaceRule{
				{
					Selector:      `serviceaccount.name == "admin"`,
					BindNamespace: `fake-${serviceaccount.namespace}`,
				},
			},
		}
		require.Equal(t, expect, got)
	})

	t.Run("create testing 2 rules", func(t *testing.T) {
		name := getTestName(t)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-type=testing",
			"-name", name,
			"-namespace-rule-selector", `serviceaccount.name == "admin"`,
			"-namespace-rule-bind-namespace", `fake-${serviceaccount.namespace}`,
			"-namespace-rule-selector", `serviceaccount.name == "bob"`,
			"-namespace-rule-bind-namespace", "other",
		}

		ui := cli.NewMockUi()
		cmd := New(ui)

		code := cmd.Run(args)
		require.Equal(t, code, 0)
		require.Empty(t, ui.ErrorWriter.String())

		got := getNamespacedTestMethod(t, client, "", name)
		expect := &api.ACLAuthMethod{
			Name: name,
			Type: "testing",
			NamespaceRules: []*api.ACLAuthMethodNamespaceRule{
				{
					Selector:      `serviceaccount.name == "admin"`,
					BindNamespace: `fake-${serviceaccount.namespace}`,
				},
				{
					Selector:      `serviceaccount.name == "bob"`,
					BindNamespace: "other",
				},
			},
		}
		require.Equal(t, expect, got)
	})
}

func TestEnterprise_AuthMethodCreateCommand_NamespaceRules_JSON(t *testing.T) {
	t.Parallel()

	testDir := testutil.TempDir(t, "acl")
	defer os.RemoveAll(testDir)

	a := agent.NewTestAgent(t, `
	primary_datacenter = "dc1"
	acl {
		enabled = true
		tokens {
			initial_management = "root"
		}
	}`)

	defer a.Shutdown()
	testrpc.WaitForLeader(t, a.RPC, "dc1")
	client := a.Client()

	t.Run("create testing 1 rule", func(t *testing.T) {
		name := getTestName(t)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-type=testing",
			"-name", name,
			"-namespace-rule-selector", `serviceaccount.name == "admin"`,
			"-namespace-rule-bind-namespace", `fake-${serviceaccount.namespace}`,
			"-format=json",
		}

		ui := cli.NewMockUi()
		cmd := New(ui)

		code := cmd.Run(args)
		out := ui.OutputWriter.String()

		require.Equal(t, code, 0)
		require.Empty(t, ui.ErrorWriter.String())

		got := getNamespacedTestMethod(t, client, "", name)
		expect := &api.ACLAuthMethod{
			Name: name,
			Type: "testing",
			NamespaceRules: []*api.ACLAuthMethodNamespaceRule{
				{
					Selector:      `serviceaccount.name == "admin"`,
					BindNamespace: `fake-${serviceaccount.namespace}`,
				},
			},
		}
		require.Equal(t, expect, got)

		var raw map[string]interface{}
		require.NoError(t, json.Unmarshal([]byte(out), &raw))
		delete(raw, "CreateIndex")
		delete(raw, "ModifyIndex")
		delete(raw, "Namespace")
		delete(raw, "Partition")

		require.Equal(t, map[string]interface{}{
			"Name":   name,
			"Type":   "testing",
			"Config": nil,
			"NamespaceRules": []interface{}{
				map[string]interface{}{
					"Selector":      `serviceaccount.name == "admin"`,
					"BindNamespace": `fake-${serviceaccount.namespace}`,
				},
			},
		}, raw)
	})

	t.Run("create testing 2 rules", func(t *testing.T) {
		name := getTestName(t)
		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-type=testing",
			"-name", name,
			"-namespace-rule-selector", `serviceaccount.name == "admin"`,
			"-namespace-rule-bind-namespace", `fake-${serviceaccount.namespace}`,
			"-namespace-rule-selector", `serviceaccount.name == "bob"`,
			"-namespace-rule-bind-namespace", "other",
			"-format=json",
		}

		ui := cli.NewMockUi()
		cmd := New(ui)

		code := cmd.Run(args)
		out := ui.OutputWriter.String()

		require.Equal(t, code, 0)
		require.Empty(t, ui.ErrorWriter.String())

		got := getNamespacedTestMethod(t, client, "", name)
		expect := &api.ACLAuthMethod{
			Name: name,
			Type: "testing",
			NamespaceRules: []*api.ACLAuthMethodNamespaceRule{
				{
					Selector:      `serviceaccount.name == "admin"`,
					BindNamespace: `fake-${serviceaccount.namespace}`,
				},
				{
					Selector:      `serviceaccount.name == "bob"`,
					BindNamespace: "other",
				},
			},
		}
		require.Equal(t, expect, got)

		var raw map[string]interface{}
		require.NoError(t, json.Unmarshal([]byte(out), &raw))
		delete(raw, "CreateIndex")
		delete(raw, "ModifyIndex")
		delete(raw, "Namespace")
		delete(raw, "Partition")

		require.Equal(t, map[string]interface{}{
			"Name":   name,
			"Type":   "testing",
			"Config": nil,
			"NamespaceRules": []interface{}{
				map[string]interface{}{
					"Selector":      `serviceaccount.name == "admin"`,
					"BindNamespace": `fake-${serviceaccount.namespace}`,
				},
				map[string]interface{}{
					"Selector":      `serviceaccount.name == "bob"`,
					"BindNamespace": "other",
				},
			},
		}, raw)
	})
}

func getNamespacedTestMethod(t *testing.T, client *api.Client, namespace, methodName string) *api.ACLAuthMethod {
	t.Helper()

	method, _, err := client.ACL().AuthMethodRead(
		methodName,
		&api.QueryOptions{Token: "root", Namespace: namespace},
	)
	require.NoError(t, err)
	require.NotNil(t, method)

	// zero these out since we don't really care
	method.CreateIndex = 0
	method.ModifyIndex = 0

	if method.Namespace == "default" {
		method.Namespace = ""
	}
	if method.Partition == "default" {
		method.Partition = ""
	}

	return method
}
