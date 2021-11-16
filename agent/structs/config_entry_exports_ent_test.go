//go:build consulent
// +build consulent

package structs

import (
	"testing"

	"github.com/hashicorp/consul/acl"
)

func TestPartitionExportsConfigEntry(t *testing.T) {
	cases := map[string]configEntryTestcase{
		"normalize: empty namespace and partition": {
			entry: &PartitionExportsConfigEntry{
				Name: "foo",
				Services: []ExportedService{
					{
						Name: "web",
						Consumers: []ServiceConsumer{
							{
								Partition: "bar",
							},
						},
					},
				},
			},
			expected: &PartitionExportsConfigEntry{
				Name: "foo",
				Services: []ExportedService{
					{
						Name:      "web",
						Namespace: acl.DefaultNamespaceName,
						Consumers: []ServiceConsumer{
							{
								Partition: "bar",
							},
						},
					},
				},
				EnterpriseMeta: *DefaultEnterpriseMetaInPartition("foo"),
			},
		},
		"normalize: overwrite mismatching partition": {
			entry: &PartitionExportsConfigEntry{
				Name: "foo",
				Services: []ExportedService{
					{
						Name: "web",
						Consumers: []ServiceConsumer{
							{
								Partition: "bar",
							},
						},
					},
				},
				EnterpriseMeta: *DefaultEnterpriseMetaInPartition("not-foo"),
			},
			expected: &PartitionExportsConfigEntry{
				Name: "foo",
				Services: []ExportedService{
					{
						Name:      "web",
						Namespace: acl.DefaultNamespaceName,
						Consumers: []ServiceConsumer{
							{
								Partition: "bar",
							},
						},
					},
				},
				EnterpriseMeta: *DefaultEnterpriseMetaInPartition("foo"),
			},
		},
		"validate: empty service name": {
			entry: &PartitionExportsConfigEntry{
				Name: "foo",
				Services: []ExportedService{
					{
						Name: "",
					},
				},
			},
			validateErr: `service name cannot be empty`,
		},
		"validate: empty consumer list": {
			entry: &PartitionExportsConfigEntry{
				Name: "foo",
				Services: []ExportedService{
					{
						Name: "web",
					},
				},
			},
			validateErr: `must have at least one consumer`,
		},
		"validate: no wildcard for partition": {
			entry: &PartitionExportsConfigEntry{
				Name: "*",
			},
			validateErr: `Name must be the name of a partition, and not a wildcard`,
		},
		"validate: no wildcard in consumer partition": {
			entry: &PartitionExportsConfigEntry{
				Name: "foo",
				Services: []ExportedService{
					{
						Name: "web",
						Consumers: []ServiceConsumer{
							{
								Partition: "*",
							},
						},
					},
				},
			},
			validateErr: `exporting to all partitions (wildcard) is not yet supported`,
		},
	}

	testConfigEntryNormalizeAndValidate(t, cases)
}
