//go:build consulent

package trafficpermissions

import (
	"testing"

	pbauth "github.com/hashicorp/consul/proto-public/pbauth/v2beta1"
)

func TestTrafficPermission_TCP_DefaultDenyEnt(t *testing.T) {
	cases := map[string]trafficPermissionsCase{
		"deny takes precedence over allow": {
			tp1: &pbauth.TrafficPermissions{
				Destination: &pbauth.Destination{
					IdentityName: staticServerIdentity,
				},
				Action: pbauth.Action_ACTION_DENY,
				Permissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								IdentityName: "static-client-1-identity",
								Namespace:    "default",
								Partition:    "default",
								Peer:         "local",
							},
						},
					},
				},
			},
			tp2: &pbauth.TrafficPermissions{
				Destination: &pbauth.Destination{
					IdentityName: staticServerIdentity,
				},
				Action: pbauth.Action_ACTION_ALLOW,
				Permissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								IdentityName: "static-client-1-identity",
								Namespace:    "default",
								Partition:    "default",
								Peer:         "local",
							},
						},
					},
				},
			},
			client1TCPSuccess:  false,
			client1EchoSuccess: false,
			client2TCPSuccess:  false,
			client2EchoSuccess: false,
		},
		"deny all exclude service + allow on that service": {
			tp1: &pbauth.TrafficPermissions{
				Destination: &pbauth.Destination{
					IdentityName: staticServerIdentity,
				},
				Action: pbauth.Action_ACTION_DENY,
				Permissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								Namespace: "default",
								Partition: "default",
								Peer:      "local",
								Exclude: []*pbauth.ExcludeSource{
									{
										IdentityName: "static-client-1-identity",
										Namespace:    "default",
										Partition:    "default",
										Peer:         "local",
									},
								},
							},
						},
					},
				},
			},
			tp2: &pbauth.TrafficPermissions{
				Destination: &pbauth.Destination{
					IdentityName: staticServerIdentity,
				},
				Action: pbauth.Action_ACTION_ALLOW,
				Permissions: []*pbauth.Permission{
					{
						Sources: []*pbauth.Source{
							{
								IdentityName: "static-client-1-identity",
								Namespace:    "default",
								Partition:    "default",
								Peer:         "local",
							},
						},
					},
				},
			},
			client1TCPSuccess:  true,
			client1EchoSuccess: true,
			client2TCPSuccess:  false,
			client2EchoSuccess: false,
		},
	}

	runTrafficPermissionsTests(t, true, cases)
}

func TestTrafficPermission_TCP_DefaultAllowEnt(t *testing.T) {
	cases := map[string]trafficPermissionsCase{
		"empty deny denies everything": {
			tp1: &pbauth.TrafficPermissions{
				Destination: &pbauth.Destination{
					IdentityName: staticServerIdentity,
				},
				Action: pbauth.Action_ACTION_DENY,
			},
			client1TCPSuccess:  false,
			client1EchoSuccess: false,
			client2TCPSuccess:  false,
			client2EchoSuccess: false,
		},
	}

	runTrafficPermissionsTests(t, false, cases)
}
