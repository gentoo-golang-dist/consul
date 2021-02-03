// +build consulent

package state

import (
	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/proto/pbnamespace"
)

func withServiceHealthEnterpriseCases(cases []serviceHealthTestCase) []serviceHealthTestCase {
	setupIndex := uint64(10)

	return append(cases,
		serviceHealthTestCase{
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
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns1"),
						},
						{
							Name:           "srv2",
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns2"),
						},
					},
					EnterpriseMeta: structs.EnterpriseMetaInitializer("ns-tgate"),
				}
				return ensureConfigEntryTxn(tx, tx.Index, configEntry, configEntry.GetEnterpriseMeta())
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
					evServiceNamespace("ns-tgate")),
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv1"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns1")),
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv2"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns2")),
				testServiceHealthEvent(nil,
					"tgate1",
					evServiceTermingGateway("tgate1"),
					evServiceNamespace("ns-tgate"),
					evNode2),
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv1"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns1"),
					evNode2),
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv2"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns2"),
					evNode2),
			},
		},
		serviceHealthTestCase{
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
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns1"),
						},
						{
							Name:           "srv2",
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns2"),
						},
					},
					EnterpriseMeta: structs.EnterpriseMetaInitializer("ns-tgate"),
				}
				err := ensureConfigEntryTxn(tx, tx.Index, configEntry, configEntry.GetEnterpriseMeta())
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
				entMeta := structs.EnterpriseMetaInitializer("ns-tgate")
				if err := s.deleteServiceTxn(tx, tx.Index, "node1", "tgate1", &entMeta); err != nil {
					return err
				}
				return s.deleteServiceTxn(tx, tx.Index, "node2", "tgate1", &entMeta)
			},
			WantEvents: []stream.Event{
				testServiceHealthDeregistrationEvent(nil,
					"tgate1",
					evServiceTermingGateway("tgate1"),
					evServiceNamespace("ns-tgate")),
				testServiceHealthDeregistrationEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv1"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns1")),
				testServiceHealthDeregistrationEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv2"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns2")),
				testServiceHealthDeregistrationEvent(nil,
					"tgate1",
					evServiceTermingGateway("tgate1"),
					evServiceNamespace("ns-tgate"),
					evNode2),
				testServiceHealthDeregistrationEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv1"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns1"),
					evNode2),
				testServiceHealthDeregistrationEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv2"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns2"),
					evNode2),
			},
		},
		serviceHealthTestCase{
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
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns1"),
						},
					},
					EnterpriseMeta: structs.EnterpriseMetaInitializer("ns-tgate"),
				}
				err := ensureConfigEntryTxn(tx, tx.Index, configEntry, configEntry.GetEnterpriseMeta())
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
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns1"),
						},
						{
							Name:           "srv2",
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns2"),
						},
					},
					EnterpriseMeta: structs.EnterpriseMetaInitializer("ns-tgate"),
				}
				return ensureConfigEntryTxn(tx, tx.Index, configEntry, configEntry.GetEnterpriseMeta())
			},
			WantEvents: []stream.Event{
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv2"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns2"),
					evServiceIndex(setupIndex)),
			},
		},
		serviceHealthTestCase{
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
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns1"),
						},
						{
							Name:           "srv2",
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns2"),
						},
					},
					EnterpriseMeta: structs.EnterpriseMetaInitializer("ns-tgate"),
				}
				err := ensureConfigEntryTxn(tx, tx.Index, configEntry, configEntry.GetEnterpriseMeta())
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
							EnterpriseMeta: structs.EnterpriseMetaInitializer("ns1"),
						},
					},
					EnterpriseMeta: structs.EnterpriseMetaInitializer("ns-tgate"),
				}
				return ensureConfigEntryTxn(tx, tx.Index, configEntry, configEntry.GetEnterpriseMeta())
			},
			WantEvents: []stream.Event{
				testServiceHealthDeregistrationEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv2"),
					evServiceNamespace("ns-tgate"),
					evOverrideNamespace("ns2")),
			},
		},
	)
}

// regNamespace option alters the base registration to be on a different namespace.
func regNamespace(req *structs.RegisterRequest) error {
	req.Service.EnterpriseMeta = structs.EnterpriseMetaInitializer("ns-tgate")
	req.Checks[1].EnterpriseMeta = structs.EnterpriseMetaInitializer("ns-tgate")
	return nil
}

// evServiceNamespace alters the expected namespace for the service
func evServiceNamespace(namespace string) func(e *stream.Event) error {
	return func(e *stream.Event) error {
		csn := getPayloadCheckServiceNode(e.Payload)

		csn.Service.EnterpriseMeta = structs.EnterpriseMetaInitializer(namespace)

		if len(csn.Checks) > 1 {
			csn.Checks[1].EnterpriseMeta = structs.EnterpriseMetaInitializer(namespace)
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
