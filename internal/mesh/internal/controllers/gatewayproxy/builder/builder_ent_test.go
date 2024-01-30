//go:build consulent

package builder

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
	"github.com/hashicorp/consul/internal/mesh/internal/controllers/gatewayproxy/fetcher"
	"github.com/hashicorp/consul/internal/mesh/internal/controllers/sidecarproxy/cache"
	"github.com/hashicorp/consul/internal/mesh/internal/types"
	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
	pbcatalog "github.com/hashicorp/consul/proto-public/pbcatalog/v2beta1"
	pbmesh "github.com/hashicorp/consul/proto-public/pbmesh/v2beta1"
	"github.com/hashicorp/consul/proto-public/pbmesh/v2beta1/pbproxystate"
	"github.com/hashicorp/consul/proto-public/pbresource"
	"github.com/hashicorp/consul/sdk/testutil"
)

func (suite *proxyStateTemplateBuilderSuite) TestProxyStateTemplateBuilder_BuildForPartitionExportedServices() {
	suite.runTestCaseWithTenancies(func(tenancy *pbresource.Tenancy) {
		c := cache.New()
		f := fetcher.New(suite.client, c)
		dc := "dc"
		trustDomain := "trustDomain"
		logger := testutil.Logger(suite.T())

		for name, workload := range map[string]*types.DecodedWorkload{
			"with address ports":    suite.workloadWithAddressPorts,
			"without address ports": suite.workloadWithOutAddressPorts,
		} {
			testutil.RunStep(suite.T(), name, func(t *testing.T) {
				builder := NewProxyStateTemplateBuilder(workload, suite.exportedServicesPartitionData.Data.Services, logger, f, dc, trustDomain)
				expectedProxyStateTemplate := &pbmesh.ProxyStateTemplate{
					ProxyState: &pbmesh.ProxyState{
						Identity: &pbresource.Reference{
							Name:    "test",
							Tenancy: tenancy,
							Type:    pbauth.WorkloadIdentityType,
						},
						Listeners: []*pbproxystate.Listener{
							{
								Name:      xdscommon.PublicListenerName,
								Direction: pbproxystate.Direction_DIRECTION_INBOUND,
								BindAddress: &pbproxystate.Listener_HostPort{
									HostPort: &pbproxystate.HostPortAddress{
										Host: "testhostname",
										Port: 443,
									},
								},
								Capabilities: []pbproxystate.Capability{
									pbproxystate.Capability_CAPABILITY_L4_TLS_INSPECTION,
								},
								DefaultRouter: &pbproxystate.Router{
									Destination: &pbproxystate.Router_L4{
										L4: &pbproxystate.L4Destination{
											Destination: &pbproxystate.L4Destination_Cluster{
												Cluster: &pbproxystate.DestinationCluster{
													Name: nullRouteClusterName,
												},
											},
											StatPrefix: "prefix",
										},
									},
								},
								Routers: []*pbproxystate.Router{
									{
										Match: &pbproxystate.Match{
											AlpnProtocols: []string{"consul~tcp"},
											ServerNames:   []string{connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, "dc", "trustDomain")},
										},
										Destination: &pbproxystate.Router_L4{
											L4: &pbproxystate.L4Destination{
												Destination: &pbproxystate.L4Destination_Cluster{
													Cluster: &pbproxystate.DestinationCluster{
														Name: fmt.Sprintf("tcp.%s", connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, "dc", "trustDomain")),
													},
												},
												StatPrefix: "prefix",
											},
										},
									},
									{
										Match: &pbproxystate.Match{
											AlpnProtocols: []string{"consul~mesh"},
											ServerNames:   []string{connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, "dc", "trustDomain")},
										},
										Destination: &pbproxystate.Router_L4{
											L4: &pbproxystate.L4Destination{
												Destination: &pbproxystate.L4Destination_Cluster{
													Cluster: &pbproxystate.DestinationCluster{
														Name: fmt.Sprintf("mesh.%s", connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, "dc", "trustDomain")),
													},
												},
												StatPrefix: "prefix",
											},
										},
									},
								},
							},
						},
						Clusters: map[string]*pbproxystate.Cluster{
							nullRouteClusterName: {
								Name: nullRouteClusterName,
								Group: &pbproxystate.Cluster_EndpointGroup{
									EndpointGroup: &pbproxystate.EndpointGroup{
										Group: &pbproxystate.EndpointGroup_Static{
											Static: &pbproxystate.StaticEndpointGroup{
												Config: &pbproxystate.StaticEndpointGroupConfig{
													ConnectTimeout: durationpb.New(10 * time.Second),
												},
											},
										},
									},
								},
								Protocol: pbproxystate.Protocol_PROTOCOL_TCP,
							},
							fmt.Sprintf("mesh.%s", connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, dc, "trustDomain")): {
								Name: fmt.Sprintf("mesh.%s", connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, dc, "trustDomain")),
								Group: &pbproxystate.Cluster_EndpointGroup{
									EndpointGroup: &pbproxystate.EndpointGroup{
										Group: &pbproxystate.EndpointGroup_Dynamic{},
									},
								},
								AltStatName: "prefix",
								Protocol:    pbproxystate.Protocol_PROTOCOL_TCP, // TODO
							},
							fmt.Sprintf("tcp.%s", connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, dc, "trustDomain")): {
								Name: fmt.Sprintf("tcp.%s", connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, dc, "trustDomain")),
								Group: &pbproxystate.Cluster_EndpointGroup{
									EndpointGroup: &pbproxystate.EndpointGroup{
										Group: &pbproxystate.EndpointGroup_Dynamic{},
									},
								},
								AltStatName: "prefix",
								Protocol:    pbproxystate.Protocol_PROTOCOL_TCP, // TODO
							},
						},
					},
					RequiredEndpoints: map[string]*pbproxystate.EndpointRef{
						fmt.Sprintf("mesh.%s", connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, dc, "trustDomain")): {
							Id: &pbresource.ID{
								Name:    "api-1",
								Type:    pbcatalog.ServiceEndpointsType,
								Tenancy: tenancy,
							},
							RoutePort: "mesh",
							MeshPort:  "mesh",
						},
						fmt.Sprintf("tcp.%s", connect.ServiceSNI("api-1", "", tenancy.Namespace, tenancy.Partition, dc, "trustDomain")): {
							Id: &pbresource.ID{
								Name:    "api-1",
								Type:    pbcatalog.ServiceEndpointsType,
								Tenancy: tenancy,
							},
							RoutePort: "tcp",
							MeshPort:  "tcp",
						},
					},
					RequiredLeafCertificates: make(map[string]*pbproxystate.LeafCertificateRef),
					RequiredTrustBundles:     make(map[string]*pbproxystate.TrustBundleRef),
				}

				require.Equal(t, expectedProxyStateTemplate, builder.Build())
			})
		}
	})
}
