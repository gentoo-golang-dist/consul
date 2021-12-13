//go:build consulent
// +build consulent

package authmethodupdate

import (
	"os"
	"testing"

	"github.com/hashicorp/go-uuid"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/testrpc"

	// activate testing auth method
	_ "github.com/hashicorp/consul/agent/consul/authmethod/testauth"
)

func TestEnterprise_AuthMethodUpdateCommand_NamespaceRules(t *testing.T) {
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

	createAuthMethod := func(t *testing.T, f func(m *api.ACLAuthMethod)) string {
		id, err := uuid.GenerateUUID()
		require.NoError(t, err)

		methodName := "test-" + id

		m := &api.ACLAuthMethod{
			Name: methodName,
			Type: "testing",
		}
		if f != nil {
			f(m)
		}

		_, _, err = client.ACL().AuthMethodCreate(m, &api.WriteOptions{Token: "root"})
		require.NoError(t, err)

		return methodName
	}

	t.Run("namespace rules only work in the default namespace", func(t *testing.T) {
		name := createAuthMethod(t, func(m *api.ACLAuthMethod) { m.Namespace = "foo" })

		args := []string{
			"-namespace", "foo",
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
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
		name := createAuthMethod(t, nil)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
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
		name := createAuthMethod(t, nil)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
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
		name := createAuthMethod(t, nil)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-name=" + name,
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
			Name:   name,
			Type:   "testing",
			Config: map[string]interface{}{},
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
		name := createAuthMethod(t, nil)

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-name=" + name,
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
			Name:   name,
			Type:   "testing",
			Config: map[string]interface{}{},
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

	t.Run("create testing merging 1 with 1 rules", func(t *testing.T) {
		name := createAuthMethod(t, func(m *api.ACLAuthMethod) {
			m.NamespaceRules = []*api.ACLAuthMethodNamespaceRule{
				{
					Selector:      `serviceaccount.name == "admin"`,
					BindNamespace: `fake-${serviceaccount.namespace}`,
				},
			}
		})

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-name=" + name,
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
			Name:   name,
			Type:   "testing",
			Config: map[string]interface{}{},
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

	t.Run("create testing no-merging 1 with 1 rules", func(t *testing.T) {
		name := createAuthMethod(t, func(m *api.ACLAuthMethod) {
			m.NamespaceRules = []*api.ACLAuthMethodNamespaceRule{
				{
					Selector:      `serviceaccount.name == "admin"`,
					BindNamespace: `fake-${serviceaccount.namespace}`,
				},
			}
		})

		args := []string{
			"-http-addr=" + a.HTTPAddr(),
			"-token=root",
			"-name=" + name,
			"-namespace-rule-selector", `serviceaccount.name == "bob"`,
			"-namespace-rule-bind-namespace", "other",
			"-no-merge",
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
					Selector:      `serviceaccount.name == "bob"`,
					BindNamespace: "other",
				},
			},
		}
		require.Equal(t, expect, got)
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
