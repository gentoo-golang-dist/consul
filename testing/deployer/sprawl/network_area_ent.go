//go:build consulent

package sprawl

import (
	"fmt"
	"time"

	retry "github.com/avast/retry-go"
	"github.com/hashicorp/consul/api"

	"github.com/hashicorp/consul/testing/deployer/topology"
)

func (s *Sprawl) initNetworkAreas() error {
	var (
		logger = s.logger.Named("network area federating")
	)
	logger.Info("awaiting network area establishment")

	createArea := func(client *api.Client, peerDatacenter string, peerServerNode *topology.Node) (string, error) {
		operator := client.Operator()
		areaID := ""
		var err error
		err = retry.Do(
			func() error {
				areaID, _, err = operator.AreaCreate(&api.Area{
					PeerDatacenter: peerDatacenter,
					RetryJoin:      []string{peerServerNode.PublicAddress()},
				}, &api.WriteOptions{})
				return err
			},
			retry.MaxDelay(5*time.Second),
			retry.Attempts(15),
		)
		return areaID, err
	}

	for _, pair := range s.topology.NetworkAreas {
		primaryCluster, ok := s.topology.Clusters[pair.Primary.Name]
		if !ok {
			return fmt.Errorf("peering references dialing cluster that does not exist: %s", pair.Primary.Name)
		}
		secondaryCluster, ok := s.topology.Clusters[pair.Secondary.Name]
		if !ok {
			return fmt.Errorf("peering references accepting cluster that does not exist: %s", pair.Secondary.Name)
		}
		logger.Info("awaiting network area establishment", "primary", primaryCluster.Name, "secondary", secondaryCluster.Name)

		secondaryServerNode0 := secondaryCluster.ServerNodes()[0]
		primararyServerNode0 := primaryCluster.ServerNodes()[0]

		primaryClusterClient := s.clients[primaryCluster.Name]
		areaID, err := createArea(primaryClusterClient, secondaryCluster.Name, secondaryServerNode0)
		if err != nil {
			return fmt.Errorf("error creating network area: %w", err)
		}

		secondaryClusterClient := s.clients[secondaryCluster.Name]
		_, err = createArea(secondaryClusterClient, primaryCluster.Name, primararyServerNode0)
		if err != nil {
			return fmt.Errorf("error creating network area: %w", err)
		}

		// Join the cluster - only the primary cluster needs to do this
		operator := primaryClusterClient.Operator()
		err = retry.Do(
			func() error {
				_, _, err := operator.AreaJoin(areaID, []string{primararyServerNode0.PublicAddress()}, &api.WriteOptions{})
				return err
			},
			retry.MaxDelay(5*time.Second),
			retry.Attempts(10),
		)
		if err != nil {
			return fmt.Errorf("error creating network area: %w", err)
		}

		err = s.waitForNetworkAreaMembersAlive(operator, areaID)
		if err != nil {
			return fmt.Errorf("timeout waiting for all members alive: %w", err)
		}

		err = validateNetworkArea(primaryClusterClient, primaryCluster.Name, secondaryClusterClient)
		if err != nil {
			return fmt.Errorf("error validating network area: %w", err)
		}
	}
	return nil
}

func (s *Sprawl) waitForNetworkAreaMembersAlive(operator *api.Operator, areaID string) error {
	err := retry.Do(
		func() error {
			members, _, err := operator.AreaMembers(areaID, &api.QueryOptions{})
			if err != nil {
				return err
			}
			if len(members) == 0 {
				return fmt.Errorf("no members in network area")
			}
			for _, member := range members {
				if member.Status != "alive" {
					return fmt.Errorf("member %s is not alive", member.Name)
				}
			}
			return err
		},
		retry.MaxDelay(5*time.Second),
		retry.Attempts(10),
	)
	return err
}

// validateNetworkArea registers a fake service in local cluster
// and checks if it can be discovered in remote cluster
func validateNetworkArea(localClient *api.Client, localClusterName string, remoteClient *api.Client) error {
	serviceName := "test-service-area"
	agent := localClient.Agent()
	err := agent.ServiceRegister(&api.AgentServiceRegistration{
		ID:   "test-service-area",
		Name: serviceName,
		Port: 1234,
	})
	if err != nil {
		return fmt.Errorf("error registering service: %w", err)
	}

	err = retry.Do(
		func() error {
			service, _, err := remoteClient.Catalog().Service(serviceName, "", &api.QueryOptions{
				Datacenter: localClusterName,
			})
			if err != nil {
				return err
			}
			if service == nil {
				return fmt.Errorf("service not found in remote cluster")
			}
			return nil
		},
		retry.MaxDelay(5*time.Second),
		retry.Attempts(10),
	)
	if err != nil {
		return fmt.Errorf("error retrieving service in network area: %w", err)
	}

	err = agent.ServiceDeregister(serviceName)
	return err
}

// waitForNetworkAreaEstablishment waits for network area to be established by checking
// - members are alive
// - validateNetworkArea
func (s *Sprawl) waitForNetworkAreaEstablishment() error {
	var (
		logger = s.logger.Named("network area")
	)
	logger.Info("awaiting network area establishment")
	startTimeTotal := time.Now()

	for _, pair := range s.topology.NetworkAreas {
		primaryCluster, ok := s.topology.Clusters[pair.Primary.Name]
		if !ok {
			return fmt.Errorf("peering references dialing cluster that does not exist: %s", pair.Primary.Name)
		}
		secondaryCluster, ok := s.topology.Clusters[pair.Secondary.Name]
		if !ok {
			return fmt.Errorf("peering references accepting cluster that does not exist: %s", pair.Secondary.Name)
		}
		logger.Info("awaiting network area establishment", "primary", primaryCluster.Name, "secondary", secondaryCluster.Name)

		primaryClusterClient := s.clients[primaryCluster.Name]
		secondaryClusterClient := s.clients[secondaryCluster.Name]

		operator := primaryClusterClient.Operator()
		areas_, _, err := operator.AreaList(&api.QueryOptions{})
		if err != nil {
			return fmt.Errorf("error listing network areas: %w", err)
		}

		foundArea := false
		for _, area := range areas_ {
			if area.PeerDatacenter != secondaryCluster.Name {
				continue
			}
			foundArea = true
			err := s.waitForNetworkAreaMembersAlive(operator, area.ID)
			if err != nil {
				return fmt.Errorf("timeout waiting for all members alive: %w", err)
			}

			err = validateNetworkArea(primaryClusterClient, primaryCluster.Name, secondaryClusterClient)
			if err != nil {
				return fmt.Errorf("error validating network area: %w", err)
			}
		}
		if !foundArea {
			return fmt.Errorf("network area not found")
		}

	}

	logger.Info("network area established", "dur", time.Since(startTimeTotal).Round(time.Second))
	return nil
}
