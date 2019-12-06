// +build consulent

package acl

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func (m *mockAuthorizer) NamespaceRead(segment string, ctx *EnterpriseAuthorizerContext) EnforcementDecision {
	ret := m.Called(segment, ctx)
	return ret.Get(0).(EnforcementDecision)
}

func (m *mockAuthorizer) NamespaceWrite(segment string, ctx *EnterpriseAuthorizerContext) EnforcementDecision {
	ret := m.Called(segment, ctx)
	return ret.Get(0).(EnforcementDecision)
}

func TestACL_EnforceEnterprise(t *testing.T) {
	t.Parallel()

	type testCase struct {
		method   string
		resource Resource
		segment  string
		access   string
		ret      EnforcementDecision
		err      string
	}

	testName := func(t testCase) string {
		if t.segment != "" {
			return fmt.Sprintf("%s/%s/%s/%s", t.resource, t.segment, t.access, t.ret.String())
		}
		return fmt.Sprintf("%s/%s/%s", t.resource, t.access, t.ret.String())
	}

	cases := []testCase{
		testCase{
			method:   "NamespaceRead",
			resource: ResourceNamespace,
			segment:  "foo",
			access:   "read",
			ret:      Deny,
		},
		testCase{
			method:   "NamespaceRead",
			resource: ResourceNamespace,
			segment:  "foo",
			access:   "read",
			ret:      Allow,
		},
		testCase{
			method:   "NamespaceWrite",
			resource: ResourceNamespace,
			segment:  "foo",
			access:   "write",
			ret:      Deny,
		},
		testCase{
			method:   "NamespaceWrite",
			resource: ResourceNamespace,
			segment:  "foo",
			access:   "write",
			ret:      Allow,
		},
	}

	for _, tcase := range cases {
		t.Run(testName(tcase), func(t *testing.T) {
			m := &mockAuthorizer{}

			if tcase.err == "" {
				var nilCtx *EnterpriseAuthorizerContext
				if tcase.segment != "" {
					m.On(tcase.method, tcase.segment, nilCtx).Return(tcase.ret)
				} else {
					m.On(tcase.method, nilCtx).Return(tcase.ret)
				}
			}

			ret, err := Enforce(m, tcase.resource, tcase.segment, tcase.access, nil)
			if tcase.err == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), tcase.err)
			}
			require.Equal(t, tcase.ret, ret)
			m.AssertExpectations(t)
		})
	}
}
