//go:build consulent
// +build consulent

package state

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func TestEventPayloadCheckServiceNode_SubjectMatchesRequest_Enterprise(t *testing.T) {
	for desc, tc := range map[string]struct {
		evt EventPayloadCheckServiceNode
		req stream.SubscribeRequest
	}{
		"exact match": {
			EventPayloadCheckServiceNode{
				Value: &structs.CheckServiceNode{
					Service: &structs.NodeService{
						Service: "foo",
						EnterpriseMeta: structs.EnterpriseMeta{
							Partition: "bar",
							Namespace: "baz",
						},
					},
				},
			},
			stream.SubscribeRequest{
				Key: "foo",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "bar",
					Namespace: "baz",
				},
			},
		},
		"mixed casing": {
			EventPayloadCheckServiceNode{
				Value: &structs.CheckServiceNode{
					Service: &structs.NodeService{
						Service: "FoO",
						EnterpriseMeta: structs.EnterpriseMeta{
							Partition: "bAr",
							Namespace: "baZ",
						},
					},
				},
			},
			stream.SubscribeRequest{
				Key: "fOo",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "BaR",
					Namespace: "bAz",
				},
			},
		},
	} {
		t.Run(desc, func(t *testing.T) {
			require.Equal(t, tc.req.Subject(), tc.evt.Subject())
		})
	}
}

func TestEventPayloadCheckServiceNode_SubjectDoesNotMatchRequest_Enterprise(t *testing.T) {
	for desc, tc := range map[string]struct {
		evt EventPayloadCheckServiceNode
		req stream.SubscribeRequest
	}{
		"different partition": {
			EventPayloadCheckServiceNode{
				Value: &structs.CheckServiceNode{
					Service: &structs.NodeService{
						Service: "foo",
						EnterpriseMeta: structs.EnterpriseMeta{
							Partition: "bar",
							Namespace: "baz",
						},
					},
				},
			},
			stream.SubscribeRequest{
				Key: "foo",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "qux",
					Namespace: "baz",
				},
			},
		},
		"different namespace": {
			EventPayloadCheckServiceNode{
				Value: &structs.CheckServiceNode{
					Service: &structs.NodeService{
						Service: "foo",
						EnterpriseMeta: structs.EnterpriseMeta{
							Partition: "bar",
							Namespace: "baz",
						},
					},
				},
			},
			stream.SubscribeRequest{
				Key: "foo",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "bar",
					Namespace: "qux",
				},
			},
		},
	} {
		t.Run(desc, func(t *testing.T) {
			require.NotEqual(t, tc.req.Subject(), tc.evt.Subject())
		})
	}
}

func TestServiceHealthEventsFromChanges_Enterprise(t *testing.T) {
	setupIndex := uint64(10)

	run := func(t *testing.T, tc eventsTestCase) {
		t.Helper()
		if !runCase(t, tc.Name, tc.run) {
			t.FailNow()
		}
	}

	run(t, eventsTestCase{
		Name: "terminating gateway registered in a different namespace from its linked services",
		Setup: func(s *Store, tx *txn) error {
			for _, ns := range []string{"ns1", "ns2", "ns-tgate"} {
				err := namespaceWriteTxn(tx, tx.Index, &pbnamespace.Namespace{
					Name: ns,
				}, true)
				if err != nil {
					return err
				}
			}

			configEntry := &structs.TerminatingGatewayConfigEntry{
				Kind: structs.TerminatingGateway,
				Name: "tgate1",
				Services: []structs.LinkedService{
					{
						Name:           "srv1",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns1"),
					},
					{
						Name:           "srv2",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns2"),
					},
				},
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns-tgate"),
			}
			return ensureConfigEntryTxn(tx, tx.Index, configEntry)
		},
		Mutate: func(s *Store, tx *txn) error {
			if err := s.ensureRegistrationTxn(
				tx, tx.Index, false,
				testServiceRegistration(nil, "tgate1", regTerminatingGateway, regNamespace), false,
			); err != nil {
				return err
			}
			return s.ensureRegistrationTxn(
				tx, tx.Index, false,
				testServiceRegistration(nil, "tgate1", regTerminatingGateway, regNamespace, regNode2), false)
		},
		WantEvents: []stream.Event{
			testServiceHealthEvent(nil,
				"tgate1",
				evServiceTermingGateway("tgate1"),
				evServiceNamespace("ns-tgate"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2")),
			testServiceHealthEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv1"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns1"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2")),
			testServiceHealthEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv2"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns2"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2")),
			testServiceHealthEvent(nil,
				"tgate1",
				evServiceTermingGateway("tgate1"),
				evServiceNamespace("ns-tgate"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evNode2),
			testServiceHealthEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv1"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns1"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evNode2),
			testServiceHealthEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv2"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns2"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evNode2),
		},
	})
	run(t, eventsTestCase{
		Name: "terminating gateway deregistered in a different namespace from its linked services",
		Setup: func(s *Store, tx *txn) error {
			for _, ns := range []string{"ns1", "ns2", "ns-tgate"} {
				err := namespaceWriteTxn(tx, tx.Index, &pbnamespace.Namespace{
					Name: ns,
				}, true)
				if err != nil {
					return err
				}
			}

			configEntry := &structs.TerminatingGatewayConfigEntry{
				Kind: structs.TerminatingGateway,
				Name: "tgate1",
				Services: []structs.LinkedService{
					{
						Name:           "srv1",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns1"),
					},
					{
						Name:           "srv2",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns2"),
					},
				},
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns-tgate"),
			}
			err := ensureConfigEntryTxn(tx, tx.Index, configEntry)
			if err != nil {
				return err
			}

			err = s.ensureRegistrationTxn(tx, tx.Index, false,
				testServiceRegistration(nil, "tgate1", regTerminatingGateway, regNamespace), false)
			if err != nil {
				return err
			}

			return s.ensureRegistrationTxn(tx, tx.Index, false,
				testServiceRegistration(nil, "tgate1", regTerminatingGateway, regNamespace, regNode2), false)
		},
		Mutate: func(s *Store, tx *txn) error {
			entMeta := structs.NewEnterpriseMetaInDefaultPartition("ns-tgate")
			if err := s.deleteServiceTxn(tx, tx.Index, "node1", "tgate1", &entMeta); err != nil {
				return err
			}
			return s.deleteServiceTxn(tx, tx.Index, "node2", "tgate1", &entMeta)
		},
		WantEvents: []stream.Event{
			testServiceHealthDeregistrationEvent(nil,
				"tgate1",
				evServiceTermingGateway("tgate1"),
				evServiceNamespace("ns-tgate"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2")),
			testServiceHealthDeregistrationEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv1"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns1"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2")),
			testServiceHealthDeregistrationEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv2"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns2"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2")),
			testServiceHealthDeregistrationEvent(nil,
				"tgate1",
				evServiceTermingGateway("tgate1"),
				evServiceNamespace("ns-tgate"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evNode2),
			testServiceHealthDeregistrationEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv1"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns1"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evNode2),
			testServiceHealthDeregistrationEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv2"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns2"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evNode2),
		},
	})
	run(t, eventsTestCase{
		Name: "change the terminating gateway config entry to add a linked service in a namespace",
		Setup: func(s *Store, tx *txn) error {
			for _, ns := range []string{"ns1", "ns2", "ns-tgate"} {
				err := namespaceWriteTxn(tx, tx.Index, &pbnamespace.Namespace{
					Name: ns,
				}, true)
				if err != nil {
					return err
				}
			}

			configEntry := &structs.TerminatingGatewayConfigEntry{
				Kind: structs.TerminatingGateway,
				Name: "tgate1",
				Services: []structs.LinkedService{
					{
						Name:           "srv1",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns1"),
					},
				},
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns-tgate"),
			}
			err := ensureConfigEntryTxn(tx, tx.Index, configEntry)
			if err != nil {
				return err
			}
			return s.ensureRegistrationTxn(tx, tx.Index, false,
				testServiceRegistration(nil, "tgate1", regTerminatingGateway, regNamespace), false)
		},
		Mutate: func(s *Store, tx *txn) error {
			configEntry := &structs.TerminatingGatewayConfigEntry{
				Kind: structs.TerminatingGateway,
				Name: "tgate1",
				Services: []structs.LinkedService{
					{
						Name:           "srv1",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns1"),
					},
					{
						Name:           "srv2",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns2"),
					},
				},
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns-tgate"),
			}
			return ensureConfigEntryTxn(tx, tx.Index, configEntry)
		},
		WantEvents: []stream.Event{
			testServiceHealthEvent(nil,
				"tgate1",
				evServiceTermingGateway("srv2"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns2"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evServiceIndex(setupIndex),
				evServiceMutatedModifyIndex,
			),
			testServiceHealthEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv1"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns1"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evServiceIndex(setupIndex),
				evServiceMutatedModifyIndex,
			),
			testServiceHealthEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv2"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns2"),
				evTerminatingGatewayVirtualIPs("srv1", "srv2"),
				evServiceIndex(setupIndex),
				evServiceMutatedModifyIndex,
			),
		},
	})
	run(t, eventsTestCase{
		Name: "change the terminating gateway config entry to remove a linked service in a namespace",
		Setup: func(s *Store, tx *txn) error {
			for _, ns := range []string{"ns1", "ns2", "ns-tgate"} {
				err := namespaceWriteTxn(tx, tx.Index, &pbnamespace.Namespace{
					Name: ns,
				}, true)
				if err != nil {
					return err
				}
			}

			configEntry := &structs.TerminatingGatewayConfigEntry{
				Kind: structs.TerminatingGateway,
				Name: "tgate1",
				Services: []structs.LinkedService{
					{
						Name:           "srv1",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns1"),
					},
					{
						Name:           "srv2",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns2"),
					},
				},
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns-tgate"),
			}
			err := ensureConfigEntryTxn(tx, tx.Index, configEntry)
			if err != nil {
				return err
			}
			return s.ensureRegistrationTxn(tx, tx.Index, false,
				testServiceRegistration(nil, "tgate1", regTerminatingGateway, regNamespace), false)
		},
		Mutate: func(s *Store, tx *txn) error {
			configEntry := &structs.TerminatingGatewayConfigEntry{
				Kind: structs.TerminatingGateway,
				Name: "tgate1",
				Services: []structs.LinkedService{
					{
						Name:           "srv1",
						EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns1"),
					},
				},
				EnterpriseMeta: structs.NewEnterpriseMetaInDefaultPartition("ns-tgate"),
			}
			return ensureConfigEntryTxn(tx, tx.Index, configEntry)
		},
		WantEvents: []stream.Event{
			testServiceHealthEvent(t,
				"tgate1",
				evServiceTermingGateway("srv1"),
				evServiceNamespace("ns-tgate"),
				evTerminatingGatewayVirtualIPs("srv1"),
				evServiceIndex(setupIndex),
				evServiceMutatedModifyIndex),
			testServiceHealthDeregistrationEvent(nil,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv2"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns2"),
				evTerminatingGatewayVirtualIPs("srv1"),
				evServiceMutatedModifyIndex),
			testServiceHealthEvent(t,
				"tgate1",
				evConnectTopic,
				evServiceTermingGateway("srv1"),
				evServiceNamespace("ns-tgate"),
				evOverrideNamespace("ns1"),
				evTerminatingGatewayVirtualIPs("srv1"),
				evServiceIndex(setupIndex),
				evServiceMutatedModifyIndex),
		},
	})
}

// regNamespace option alters the base registration to be on a different namespace.
func regNamespace(req *structs.RegisterRequest) error {
	req.Service.EnterpriseMeta = structs.NewEnterpriseMetaInDefaultPartition("ns-tgate")
	req.Checks[1].EnterpriseMeta = structs.NewEnterpriseMetaInDefaultPartition("ns-tgate")
	return nil
}

// evServiceNamespace alters the expected namespace for the service
func evServiceNamespace(namespace string) func(e *stream.Event) error {
	return func(e *stream.Event) error {
		csn := getPayloadCheckServiceNode(e.Payload)

		csn.Service.EnterpriseMeta = structs.NewEnterpriseMetaInDefaultPartition(namespace)

		if len(csn.Checks) > 1 {
			csn.Checks[1].EnterpriseMeta = structs.NewEnterpriseMetaInDefaultPartition(namespace)
		}

		return nil
	}
}

// evOverrideNamespace alters the expected override namespace for the event
func evOverrideNamespace(namespace string) func(e *stream.Event) error {
	return func(e *stream.Event) error {
		if e.Topic == topicServiceHealthConnect {
			payload := e.Payload.(EventPayloadCheckServiceNode)
			payload.overrideNamespace = namespace
			e.Payload = payload
		}

		return nil
	}
}

// evOverridePartition alters the expected override partition for the event
func evOverridePartition(partition string) func(e *stream.Event) error {
	return func(e *stream.Event) error {
		if e.Topic == topicServiceHealthConnect {
			payload := e.Payload.(EventPayloadCheckServiceNode)
			payload.overridePartition = partition
			e.Payload = payload
		}

		return nil
	}
}
