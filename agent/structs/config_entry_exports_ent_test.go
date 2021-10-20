// +build consulent

package structs

import (
	"testing"

	"github.com/hashicorp/consul/acl"
)

func TestServiceExportsConfigEntry(t *testing.T) {
	cases := map[string]configEntryTestcase{
		"normalize: empty service namespace": {
			entry: &ServiceExportsConfigEntry{
				Partition: "foo",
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
			expected: &ServiceExportsConfigEntry{
				Partition: "foo",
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
			entry: &ServiceExportsConfigEntry{
				Partition: "foo",
				Services: []ExportedService{
					{
						Name: "",
					},
				},
			},
			validateErr: `service name cannot be empty`,
		},
		"validate: empty consumer list": {
			entry: &ServiceExportsConfigEntry{
				Partition: "foo",
				Services: []ExportedService{
					{
						Name: "web",
					},
				},
			},
			validateErr: `must have at least one consumer`,
		},
		"validate: no wildcard for partition": {
			entry: &ServiceExportsConfigEntry{
				Partition: "*",
			},
			validateErr: `Partition must be the name of a partition, and not a wildcard`,
		},
		"validate: no wildcard in consumer partition": {
			entry: &ServiceExportsConfigEntry{
				Partition: "foo",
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
