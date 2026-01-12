// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package api

// ImportedService represents a service that is imported into a partition
// from another partition in the same datacenter
type ImportedService struct {
	// Service is the name of the imported service
	Service string

	// Namespace of the imported service
	Namespace string `json:",omitempty"`

	// SourcePartition is the partition that exports this service
	SourcePartition string `json:",omitempty"`
}

// ImportedServicesResponse represents the response from the imported-services API
type ImportedServicesResponse struct {
	// Partition is the partition being queried
	Partition string

	// ImportedServices is the list of services imported into the partition
	ImportedServices []ImportedService
}

// ImportedServices returns the list of services imported into the specified partition
// from other partitions in the same datacenter. The partition can be specified
// via the QueryOptions.
func (c *Client) ImportedServices(q *QueryOptions) (*ImportedServicesResponse, *QueryMeta, error) {
	r := c.newRequest("GET", "/v1/imported-services")
	r.setQueryOptions(q)
	rtt, resp, err := c.doRequest(r)
	if err != nil {
		return nil, nil, err
	}
	defer closeResponseBody(resp)
	if err := requireOK(resp); err != nil {
		return nil, nil, err
	}

	qm := &QueryMeta{}
	parseQueryMeta(resp, qm)
	qm.RequestTime = rtt

	var impSvcsResp ImportedServicesResponse

	if err := decodeBody(resp, &impSvcsResp); err != nil {
		return nil, nil, err
	}

	return &impSvcsResp, qm, nil
}
