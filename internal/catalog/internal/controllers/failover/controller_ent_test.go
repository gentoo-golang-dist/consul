//go:build consulent

// This file tests the behaviour of the controller
// when handling sameness groups.

package failover

import (
	"testing"

	"github.com/hashicorp/consul/internal/catalog/internal/controllers/failover/expander"
	"github.com/hashicorp/consul/internal/catalog/internal/types"
	"github.com/hashicorp/consul/internal/controller"
	"github.com/hashicorp/consul/internal/controller/controllertest"
	"github.com/hashicorp/consul/internal/multicluster"
	"github.com/hashicorp/consul/internal/resource"
	rtest "github.com/hashicorp/consul/internal/resource/resourcetest"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmulticluster "github.com/hashicorp/consul/proto-public/pbmulticluster/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbresource"
)

func TestController_WithSamenessGroup(t *testing.T) {
	tenancies := rtest.TestTenancies()
	tenancies = append(tenancies, rtest.Tenancy("part-3.default"), rtest.Tenancy("part-3.bar"), rtest.Tenancy("part-4.default"), rtest.Tenancy("part-4.bar"), rtest.Tenancy("part-1.default"), rtest.Tenancy("part-1.bar"))
	clientRaw := controllertest.NewControllerTestBuilder().
		WithTenancies(tenancies...).
		WithResourceRegisterFns(types.Register, multicluster.RegisterTypes).
		WithControllerRegisterFns(func(mgr *controller.Manager) {
			mgr.Register(FailoverPolicyController(expander.GetSamenessGroupExpander()))
		}).
		Run(t)
	client := rtest.NewClient(clientRaw)

	for _, tenancy := range rtest.TestTenancies() {
		t.Run(tenancySubTestName(tenancy), func(t *testing.T) {
			tenancy := tenancy

			// Create an advance pointer to some services.
			apiSvcData := &pbcatalog.Service{
				Ports: []*pbcatalog.ServicePort{
					{
						TargetPort: "http",
						Protocol:   pbcatalog.Protocol_PROTOCOL_HTTP,
					},
				},
			}
			makeAPIService := func(partition string) *pbresource.Reference {
				api := rtest.Resource(pbcatalog.ServiceType, "api").
					WithData(t, apiSvcData).
					WithTenancy(&pbresource.Tenancy{
						Partition: partition,
						Namespace: tenancy.Namespace,
						PeerName:  resource.DefaultPeerName,
					}).
					Write(t, client)
				return resource.Reference(api.Id, "")
			}
			apiLocalRef := makeAPIService(tenancy.Partition)
			apiAP4Ref := makeAPIService("part-4")
			apiAP3Ref := makeAPIService("part-3")

			apiAP1ID := rtest.Resource(pbcatalog.ServiceType, "api").
				WithData(t, apiSvcData).
				WithTenancy(&pbresource.Tenancy{
					Partition: "part-1",
					Namespace: tenancy.Namespace,
					PeerName:  resource.DefaultPeerName,
				}).
				ID()
			apiAP1Ref := resource.Reference(apiAP1ID, "")

			samenessGroupData := &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: tenancy.Partition,
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "part-3",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "part-1",
						},
					},
				},
			}
			rtest.Resource(pbmulticluster.SamenessGroupType, "sg-1").
				WithData(t, samenessGroupData).
				WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
				Write(t, client)

			failoverData := &pbcatalog.FailoverPolicy{
				Config: &pbcatalog.FailoverConfig{
					SamenessGroup: "sg-1",
				},
			}
			failover := rtest.Resource(pbcatalog.FailoverPolicyType, "api").
				WithData(t, failoverData).
				WithTenancy(tenancy).
				Write(t, client)

			t.Cleanup(func() { client.MustDelete(t, failover.Id) })

			expectedComputedFP := &pbcatalog.ComputedFailoverPolicy{
				PortConfigs: map[string]*pbcatalog.FailoverConfig{
					"http": {
						Destinations: []*pbcatalog.FailoverDestination{
							{
								Ref:  apiLocalRef,
								Port: "http",
							},
							{
								Ref:  apiAP3Ref,
								Port: "http",
							},
						},
					},
				},
				BoundReferences: []*pbresource.Reference{apiLocalRef, apiAP3Ref, apiAP1Ref},
			}
			waitAndAssertComputedFailoverPolicy(t, client, failover.Id, expectedComputedFP, ConditionMissingDestinationService(apiAP1Ref))

			apiAP1Ref = makeAPIService("part-1")
			expectedComputedFP = &pbcatalog.ComputedFailoverPolicy{
				PortConfigs: map[string]*pbcatalog.FailoverConfig{
					"http": {
						Destinations: []*pbcatalog.FailoverDestination{
							{
								Ref:  apiLocalRef,
								Port: "http",
							},
							{
								Ref:  apiAP3Ref,
								Port: "http",
							},
							{

								Ref:  apiAP1Ref,
								Port: "http",
							},
						},
					},
				},
				BoundReferences: []*pbresource.Reference{apiLocalRef, apiAP3Ref, apiAP1Ref},
			}

			waitAndAssertComputedFailoverPolicy(t, client, failover.Id, expectedComputedFP, ConditionOK)

			samenessGroupData = &pbmulticluster.SamenessGroup{
				Members: []*pbmulticluster.SamenessGroupMember{
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: tenancy.Partition,
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "part-3",
						},
					},
					{
						Member: &pbmulticluster.SamenessGroupMember_Partition{
							Partition: "part-4",
						},
					},
				},
			}
			sg := rtest.Resource(pbmulticluster.SamenessGroupType, "sg-1").
				WithData(t, samenessGroupData).
				WithTenancy(&pbresource.Tenancy{Partition: tenancy.Partition}).
				Write(t, client)

			expectedComputedFP = &pbcatalog.ComputedFailoverPolicy{
				PortConfigs: map[string]*pbcatalog.FailoverConfig{
					"http": {
						Destinations: []*pbcatalog.FailoverDestination{
							{
								Ref:  apiLocalRef,
								Port: "http",
							},
							{
								Ref:  apiAP3Ref,
								Port: "http",
							}, {
								Ref:  apiAP4Ref,
								Port: "http",
							}},
					},
				},
				BoundReferences: []*pbresource.Reference{apiLocalRef, apiAP3Ref, apiAP4Ref},
			}
			waitAndAssertComputedFailoverPolicy(t, client, failover.Id, expectedComputedFP, ConditionOK)

			client.MustDelete(t, sg.Id)
			expectedComputedFP = &pbcatalog.ComputedFailoverPolicy{
				BoundReferences: []*pbresource.Reference{apiLocalRef},
			}

			waitAndAssertComputedFailoverPolicy(t, client, failover.Id, expectedComputedFP, ConditionMissingSamenessGroup(resource.Reference(sg.Id, "")))
		})
	}
}
