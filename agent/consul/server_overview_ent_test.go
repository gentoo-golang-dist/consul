//go:build consulent
// +build consulent

package consul

import (
	"testing"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/stretchr/testify/require"
)

func TestCatalogOverview_Enterprise(t *testing.T) {
	defaultFooMeta := structs.NewEnterpriseMetaWithPartition(acl.DefaultPartitionName, "foo")
	aFooMeta := structs.NewEnterpriseMetaWithPartition("a", "foo")
	aDefaultMeta := structs.EnterpriseMeta{Partition: "a"}

	cases := []struct {
		name     string
		nodes    []*structs.Node
		services []*structs.ServiceNode
		checks   []*structs.HealthCheck
		expected structs.CatalogSummary
	}{
		{
			name: "checks in different partitions/namespaces",
			checks: []*structs.HealthCheck{
				// default partition/ns
				{Node: "node1", Name: "checkA", CheckID: "check1", Status: api.HealthPassing},
				{Node: "node1", Name: "checkA", CheckID: "check2", Status: api.HealthWarning},
				{Node: "node1", Name: "checkB", CheckID: "check3", Status: api.HealthCritical},
				// default partition, non-default ns
				{Node: "node1", Name: "checkA", CheckID: "check4", Status: api.HealthWarning, EnterpriseMeta: defaultFooMeta},
				{Node: "node1", Name: "checkB", CheckID: "check5", Status: api.HealthCritical, EnterpriseMeta: defaultFooMeta},
				// non-default partition, default ns
				{Node: "node1", Name: "checkA", CheckID: "check6", Status: api.HealthPassing, EnterpriseMeta: aDefaultMeta},
				{Node: "node1", Name: "checkB", CheckID: "check7", Status: api.HealthCritical, EnterpriseMeta: aDefaultMeta},
				// non-default partition, non-default ns
				{Node: "node1", Name: "checkA", CheckID: "check8", Status: api.HealthPassing, EnterpriseMeta: aFooMeta},
				{Node: "node1", Name: "checkB", CheckID: "check9", Status: api.HealthWarning, EnterpriseMeta: aFooMeta},
				{Node: "node1", Name: "checkB", CheckID: "check10", Status: api.HealthPassing, EnterpriseMeta: aFooMeta},
			},
			expected: structs.CatalogSummary{
				Checks: []structs.HealthSummary{
					// default partition/ns
					{Name: "checkA", Total: 2, Passing: 1, Warning: 1},
					{Name: "checkB", Total: 1, Critical: 1},
					// default partition, non-default ns
					{Name: "checkA", Total: 1, Warning: 1, EnterpriseMeta: defaultFooMeta},
					{Name: "checkB", Total: 1, Critical: 1, EnterpriseMeta: defaultFooMeta},
					// non-default partition, default ns
					{Name: "checkA", Total: 1, Passing: 1, EnterpriseMeta: aDefaultMeta},
					{Name: "checkB", Total: 1, Critical: 1, EnterpriseMeta: aDefaultMeta},
					// non-default partition, non-default ns
					{Name: "checkA", Total: 1, Passing: 1, EnterpriseMeta: aFooMeta},
					{Name: "checkB", Total: 2, Passing: 1, Warning: 1, EnterpriseMeta: aFooMeta},
				},
			},
		},
		{
			name: "nodes in different partitions",
			nodes: []*structs.Node{
				{Node: "node1"},
				{Node: "node2"},
				{Node: "node3"},
				{Node: "node4"},
				{Node: "node1", Partition: "a"},
				{Node: "node2", Partition: "a"},
			},
			checks: []*structs.HealthCheck{
				{Node: "node1", Name: "check1", CheckID: "check1", Status: api.HealthPassing},
				{Node: "node2", Name: "check1", CheckID: "check1", Status: api.HealthWarning},
				{Node: "node3", Name: "check1", CheckID: "check1", Status: api.HealthCritical},
				{Node: "node1", Name: "check1", CheckID: "check1", Status: api.HealthWarning, EnterpriseMeta: aDefaultMeta},
				{Node: "node2", Name: "check1", CheckID: "check1", Status: api.HealthCritical, EnterpriseMeta: aDefaultMeta},
			},
			expected: structs.CatalogSummary{
				Nodes: []structs.HealthSummary{
					{Total: 4, Passing: 2, Warning: 1, Critical: 1},
					{Total: 2, Warning: 1, Critical: 1, EnterpriseMeta: aDefaultMeta},
				},
				Checks: []structs.HealthSummary{
					{Name: "check1", Total: 3, Passing: 1, Warning: 1, Critical: 1},
					{Name: "check1", Total: 2, Warning: 1, Critical: 1, EnterpriseMeta: aDefaultMeta},
				},
			},
		},
		{
			name: "service in two different partitions and namespaces",
			nodes: []*structs.Node{
				{Node: "node1"},
				{Node: "node2", Partition: "a"},
			},
			services: []*structs.ServiceNode{
				{Node: "node1", ServiceName: "service1", ServiceID: "id1"},
				{Node: "node1", ServiceName: "service1", ServiceID: "id2", EnterpriseMeta: defaultFooMeta},
				{Node: "node2", ServiceName: "service1", ServiceID: "id3", EnterpriseMeta: aDefaultMeta},
				{Node: "node2", ServiceName: "service1", ServiceID: "id4", EnterpriseMeta: aFooMeta},
			},
			checks: []*structs.HealthCheck{
				{Node: "node1", Name: "check1", CheckID: "check1", ServiceID: "id1", Status: api.HealthPassing},
				{Node: "node1", Name: "check1", CheckID: "check2", ServiceID: "id2", Status: api.HealthWarning, EnterpriseMeta: defaultFooMeta},
				{Node: "node2", Name: "check1", CheckID: "check1", ServiceID: "id3", Status: api.HealthCritical, EnterpriseMeta: aDefaultMeta},
				{Node: "node2", Name: "check1", CheckID: "check2", ServiceID: "id4", Status: api.HealthPassing, EnterpriseMeta: aFooMeta},
			},
			expected: structs.CatalogSummary{
				Nodes: []structs.HealthSummary{
					{Total: 1, Passing: 1},
					{Total: 1, Passing: 1, EnterpriseMeta: aDefaultMeta},
				},
				Services: []structs.HealthSummary{
					{Name: "service1", Total: 1, Passing: 1},
					{Name: "service1", Total: 1, Warning: 1, EnterpriseMeta: defaultFooMeta},
					{Name: "service1", Total: 1, Critical: 1, EnterpriseMeta: aDefaultMeta},
					{Name: "service1", Total: 1, Passing: 1, EnterpriseMeta: aFooMeta},
				},
				Checks: []structs.HealthSummary{
					{Name: "check1", Total: 1, Passing: 1},
					{Name: "check1", Total: 1, Warning: 1, EnterpriseMeta: defaultFooMeta},
					{Name: "check1", Total: 1, Critical: 1, EnterpriseMeta: aDefaultMeta},
					{Name: "check1", Total: 1, Passing: 1, EnterpriseMeta: aFooMeta},
				},
			},
		},
		{
			name: "multiple services in two partitions",
			nodes: []*structs.Node{
				{Node: "node1"},
				{Node: "node2", Partition: "a"},
			},
			services: []*structs.ServiceNode{
				{Node: "node1", ServiceName: "service1", ServiceID: "id1"},
				{Node: "node1", ServiceName: "service2", ServiceID: "id2"},
				{Node: "node2", ServiceName: "service1", ServiceID: "id3", EnterpriseMeta: aDefaultMeta},
				{Node: "node2", ServiceName: "service2", ServiceID: "id4", EnterpriseMeta: aDefaultMeta},
			},
			checks: []*structs.HealthCheck{
				{Node: "node1", Name: "check1", CheckID: "check1", ServiceID: "id1", Status: api.HealthPassing},
				{Node: "node1", Name: "check2", CheckID: "check2", ServiceID: "id2", Status: api.HealthWarning},
				{Node: "node2", Name: "check1", CheckID: "check1", ServiceID: "id3", Status: api.HealthCritical, EnterpriseMeta: aDefaultMeta},
				{Node: "node2", Name: "check2", CheckID: "check2", ServiceID: "id4", Status: api.HealthPassing, EnterpriseMeta: aDefaultMeta},
			},
			expected: structs.CatalogSummary{
				Nodes: []structs.HealthSummary{
					{Total: 1, Passing: 1},
					{Total: 1, Passing: 1, EnterpriseMeta: aDefaultMeta},
				},
				Services: []structs.HealthSummary{
					{Name: "service1", Total: 1, Passing: 1},
					{Name: "service2", Total: 1, Warning: 1},
					{Name: "service1", Total: 1, Critical: 1, EnterpriseMeta: aDefaultMeta},
					{Name: "service2", Total: 1, Passing: 1, EnterpriseMeta: aDefaultMeta},
				},
				Checks: []structs.HealthSummary{
					{Name: "check1", Total: 1, Passing: 1},
					{Name: "check2", Total: 1, Warning: 1},
					{Name: "check1", Total: 1, Critical: 1, EnterpriseMeta: aDefaultMeta},
					{Name: "check2", Total: 1, Passing: 1, EnterpriseMeta: aDefaultMeta},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := getCatalogOverview(&structs.CatalogContents{
				Nodes:    tc.nodes,
				Services: tc.services,
				Checks:   tc.checks,
			})
			require.ElementsMatch(t, tc.expected.Nodes, summary.Nodes)
			require.ElementsMatch(t, tc.expected.Services, summary.Services)
			require.ElementsMatch(t, tc.expected.Checks, summary.Checks)
		})
	}
}
