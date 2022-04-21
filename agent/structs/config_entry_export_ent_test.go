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
	}

	testConfigEntryNormalizeAndValidate(t, cases)
}
