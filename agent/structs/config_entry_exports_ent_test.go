//go:build consulent
// +build consulent

package structs

import (
	"testing"

	"github.com/hashicorp/consul/acl"
)

func TestExportedServicesConfigEntry_Enterprise(t *testing.T) {
	cases := map[string]configEntryTestcase{
		"normalize: empty namespace and partition": {
			entry: &ExportedServicesConfigEntry{
				Name: "default",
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
			expected: &ExportedServicesConfigEntry{
				Name: "default",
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
				EnterpriseMeta: *DefaultEnterpriseMetaInPartition("default"),
			},
		},
		"normalize: overwrite mismatching partition": {
			entry: &ExportedServicesConfigEntry{
				Name: "default",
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
			expected: &ExportedServicesConfigEntry{
				Name: "default",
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
				EnterpriseMeta: *DefaultEnterpriseMetaInPartition("default"),
			},
		},
		"validate: empty name": {
			entry: &ExportedServicesConfigEntry{
				Name: "",
			},
			validateErr: `Name is required`,
		},
		"validate: wildcard namespace but exact name": {
			entry: &ExportedServicesConfigEntry{
				Name: "default",
				Services: []ExportedService{
					{
						Name:      "web",
						Namespace: WildcardSpecifier,
					},
				},
			},
			validateErr: "service name must be wildcard if namespace is wildcard",
		},
		"validate: wildcard name": {
			entry: &ExportedServicesConfigEntry{
				Name: WildcardSpecifier,
			},
			validateErr: `exported-services Name must be the name of a partition, and not a wildcard`,
		},
		"validate: cannot specify consumer with sameness group and peername": {
			entry: &ExportedServicesConfigEntry{
				Name: "default",
				Services: []ExportedService{
					{
						Name: "web",
						Consumers: []ServiceConsumer{
							{
								SamenessGroup: "sg",
								Peer:          "bar",
							},
						},
					},
				},
			},
			validateErr: `Services[0].Consumers[0]: must define at most one of Peer, Partition, or SamenessGroup`,
		},
		"validate: cannot specify consumer with sameness group and partition": {
			entry: &ExportedServicesConfigEntry{
				Name: "default",
				Services: []ExportedService{
					{
						Name: "web",
						Consumers: []ServiceConsumer{
							{
								SamenessGroup: "sg",
								Partition:     "foo",
							},
						},
					},
				},
			},
			validateErr: `Services[0].Consumers[0]: must define at most one of Peer, Partition, or SamenessGroup`,
		},
	}

	testConfigEntryNormalizeAndValidate(t, cases)
}
