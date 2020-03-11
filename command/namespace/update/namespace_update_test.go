// +build consulent

package update

import (
	"testing"

	"github.com/hashicorp/consul/agent"
	"github.com/hashicorp/consul/api"
	"github.com/mitchellh/cli"
	"github.com/stretchr/testify/require"
)

func TestNamespaceCreate_noTabs(t *testing.T) {
	t.Parallel()

	require.NotContains(t, New(cli.NewMockUi()).Help(), "\t")
}

func TestNamespaceUpdate(t *testing.T) {
	t.Parallel()

	a := agent.NewTestAgent(t, t.Name(), agent.TestACLConfigWithParams(nil))
	defer a.Shutdown()

	client := a.Client()

	qopts := &api.QueryOptions{Token: agent.TestDefaultMasterToken}
	wopts := &api.WriteOptions{Token: agent.TestDefaultMasterToken}

	freshCLI := func() (*cmd, *cli.MockUi) {
		ui := cli.NewMockUi()
		return New(ui), ui
	}

	// create a few things via the API
	_, _, err := client.Namespaces().Create(&api.Namespace{Name: "foo"}, wopts)
	require.NoError(t, err)

	// create a bunch of ACLs
	policy1, _, err := client.ACL().PolicyCreate(&api.ACLPolicy{Name: "policy1", Rules: `operator = "read"`}, wopts)
	require.NoError(t, err)
	policy2, _, err := client.ACL().PolicyCreate(&api.ACLPolicy{Name: "policy2", Rules: `operator = "write"`}, wopts)
	require.NoError(t, err)
	policy3, _, err := client.ACL().PolicyCreate(&api.ACLPolicy{Name: "policy3", Rules: `acl = "write"`}, wopts)
	require.NoError(t, err)
	role1, _, err := client.ACL().RoleCreate(&api.ACLRole{Name: "role1", ServiceIdentities: []*api.ACLServiceIdentity{&api.ACLServiceIdentity{ServiceName: "web"}}}, wopts)
	require.NoError(t, err)
	role2, _, err := client.ACL().RoleCreate(&api.ACLRole{Name: "role2", ServiceIdentities: []*api.ACLServiceIdentity{&api.ACLServiceIdentity{ServiceName: "api"}}}, wopts)
	require.NoError(t, err)
	role3, _, err := client.ACL().RoleCreate(&api.ACLRole{Name: "role3", ServiceIdentities: []*api.ACLServiceIdentity{&api.ACLServiceIdentity{ServiceName: "another"}}}, wopts)
	require.NoError(t, err)

	args := []string{
		"-token", agent.TestDefaultMasterToken,
		"-http-addr=" + a.HTTPAddr(),
		"-name", "foo",
		"-description", "foo",
		"-meta", "foo=bar",
		"-default-policy-id", policy1.ID,
		"-default-policy-name", policy2.Name,
		"-default-role-id", role1.ID,
		"-default-role-name", role2.Name,
	}

	c, ui := freshCLI()
	code := c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	ns, _, err := client.Namespaces().Read("foo", qopts)
	require.NoError(t, err)
	require.NotNil(t, ns)
	require.Equal(t, "foo", ns.Description)
	expectedMeta := map[string]string{
		"foo": "bar",
	}
	require.Equal(t, expectedMeta, ns.Meta)

	expectedPolicyLinks := []api.ACLLink{
		api.ACLLink{ID: policy1.ID, Name: policy1.Name},
		api.ACLLink{ID: policy2.ID, Name: policy2.Name},
	}
	expectedRoleLinks := []api.ACLLink{
		api.ACLLink{ID: role1.ID, Name: role1.Name},
		api.ACLLink{ID: role2.ID, Name: role2.Name},
	}

	require.NotNil(t, ns.ACLs)
	require.ElementsMatch(t, expectedPolicyLinks, ns.ACLs.PolicyDefaults)
	require.ElementsMatch(t, expectedRoleLinks, ns.ACLs.RoleDefaults)

	// now merge in some more meta
	args = []string{
		"-token", agent.TestDefaultMasterToken,
		"-http-addr=" + a.HTTPAddr(),
		"-name", "foo",
		"-merge-meta",
		"-meta", "blah=arg",
		"-merge-acls",
		"-default-policy-id", policy3.ID,
		"-default-role-id", role3.ID,
	}

	c, ui = freshCLI()
	code = c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	ns, _, err = client.Namespaces().Read("foo", qopts)
	require.NoError(t, err)
	require.NotNil(t, ns)
	// description didn't get blown away
	require.Equal(t, "foo", ns.Description)
	expectedMeta = map[string]string{
		// foo=bar is still in the meta
		"foo":  "bar",
		"blah": "arg",
	}
	require.Equal(t, expectedMeta, ns.Meta)

	expectedPolicyLinks = []api.ACLLink{
		api.ACLLink{ID: policy1.ID, Name: policy1.Name},
		api.ACLLink{ID: policy2.ID, Name: policy2.Name},
		api.ACLLink{ID: policy3.ID, Name: policy3.Name},
	}
	expectedRoleLinks = []api.ACLLink{
		api.ACLLink{ID: role1.ID, Name: role1.Name},
		api.ACLLink{ID: role2.ID, Name: role2.Name},
		api.ACLLink{ID: role3.ID, Name: role3.Name},
	}

	require.NotNil(t, ns.ACLs)
	require.ElementsMatch(t, expectedPolicyLinks, ns.ACLs.PolicyDefaults)
	require.ElementsMatch(t, expectedRoleLinks, ns.ACLs.RoleDefaults)

	args = []string{
		"-token", agent.TestDefaultMasterToken,
		"-http-addr=" + a.HTTPAddr(),
		"-name", "foo",
		"-meta", "foo=bar",
		"-default-policy-id", policy1.ID,
		"-default-role-id", role1.ID,
	}

	c, ui = freshCLI()
	code = c.Run(args)
	require.Empty(t, ui.ErrorWriter.String())
	require.Equal(t, 0, code)

	ns, _, err = client.Namespaces().Read("foo", qopts)
	require.NoError(t, err)
	require.NotNil(t, ns)
	// description didn't get blown away
	require.Equal(t, "foo", ns.Description)
	expectedMeta = map[string]string{
		"foo": "bar",
	}
	require.Equal(t, expectedMeta, ns.Meta)
	expectedPolicyLinks = []api.ACLLink{
		api.ACLLink{ID: policy1.ID, Name: policy1.Name},
	}
	expectedRoleLinks = []api.ACLLink{
		api.ACLLink{ID: role1.ID, Name: role1.Name},
	}

	require.NotNil(t, ns.ACLs)
	require.ElementsMatch(t, expectedPolicyLinks, ns.ACLs.PolicyDefaults)
	require.ElementsMatch(t, expectedRoleLinks, ns.ACLs.RoleDefaults)
}
