// +build consulent

package state

import (
	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/consul/agent/structs"
)

func withServiceHealthEnterpriseCases(cases []serviceHealthTestCase) []serviceHealthTestCase {
	return append(cases,
		serviceHealthTestCase{
			Name: "terminating gateway registered after config entry exists",
			Setup: func(s *Store, tx *txn) error {
				// TODO: register namespaces ns1, ns2, ns-tgate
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
				return ensureConfigEntryTxn(tx, tx.Index, configEntry, structs.DefaultEnterpriseMeta())
			},
			Mutate: func(s *Store, tx *txn) error {
				if err := s.ensureRegistrationTxn(
					tx, tx.Index, false,
					testServiceRegistration(nil, "tgate1", regTerminatingGateway), false,
				); err != nil {
					return err
				}
				return s.ensureRegistrationTxn(
					tx, tx.Index, false,
					testServiceRegistration(nil, "tgate1", regTerminatingGateway, regNode2), false)
			},
			WantEvents: []stream.Event{
				testServiceHealthEvent(nil,
					"tgate1",
					evServiceTermingGateway("tgate1")),
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv1")),
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv2")),
				testServiceHealthEvent(nil,
					"tgate1",
					evServiceTermingGateway("tgate1"),
					evNode2),
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv1"),
					evNode2),
				testServiceHealthEvent(nil,
					"tgate1",
					evConnectTopic,
					evServiceTermingGateway("srv2"),
					evNode2),
			},
		})
}
