//go:build consulent
// +build consulent

package prepared_query

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
)

func TestTemplate_Enterprise_Compile(t *testing.T) {
	t.Parallel()

	query := &structs.PreparedQuery{}
	query.Template.Type = structs.QueryTemplateTypeNamePrefixMatch
	query.Template.Regexp = "^([^.]*).([^.]*)$"
	query.Service.Service = "${match(1)}"
	query.Service.EnterpriseMeta.Namespace = "${match(2)}"
	ct, err := Compile(query)
	require.NoError(t, err)
	require.True(t, IsTemplate(query), "should be a template")

	actual, err := ct.Render("foo.ns1", structs.QuerySource{Segment: "segment-foo"})
	require.NoError(t, err)

	expected := &structs.PreparedQuery{
		Template: structs.QueryTemplateOptions{
			Type:   structs.QueryTemplateTypeNamePrefixMatch,
			Regexp: "^([^.]*).([^.]*)$",
		},
		Service: structs.ServiceQuery{
			Service:        "foo",
			EnterpriseMeta: acl.EnterpriseMeta{Namespace: "ns1"},
		},
	}

	require.Equal(t, expected, actual)
}
