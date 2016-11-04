package snapshot

import (
	"log"
	"time"

	"github.com/hashicorp/consul/api"
)

type AgentConfig struct {
	Interval time.Duration
	Stale    bool
}

type Agent struct {
	config    *AgentConfig
	logger    *log.Logger
	client    *api.Client
	librarian Librarian
}

func NewAgent(config *AgentConfig, logger *log.Logger, client *api.Client) (*Agent, error) {
	agent := &Agent{
		config: config,
		logger: logger,
		client: client,
	}

	var err error
	agent.librarian, err = NewFileLibrarian("/tmp/todo")
	if err != nil {
		return nil, err
	}

	return agent, nil
}

func (a *Agent) Run(shutdownCh chan struct{}) {
	a.logger.Printf("[INFO] Snapshot agent started")
	if err := a.syncService(); err != nil {
		a.logger.Printf("[ERR] Failed to register service: %v", err)
	}
	// TODO - wait group
	go func() {
		for {
			select {
			case <-time.After(5 * time.Second):
				a.client.Agent().UpdateTTL("consul-snapshot-ttl", "", api.HealthPassing)
			case <-shutdownCh:
				return
			}
		}
	}()
	defer func() {
		if err := a.removeService(); err != nil {
			a.logger.Printf("[ERR] Failed to deregister service: %v", err)
		}
	}()
	for {
		a.logger.Printf("[DEBUG] Waiting %v until next snapshot...", a.config.Interval)

		select {
		case <-time.After(a.config.Interval):
		case <-shutdownCh:
			return
		}

		// TODO - stale
		snap, _, err := a.client.Snapshot().Save(nil)
		if err != nil {
			a.logger.Printf("[ERR] Failed to take snapshot: %v", err)
			continue
		}
		defer snap.Close()

		id := SnapshotID(time.Now().UTC().UnixNano())
		if err := a.librarian.Create(id, snap); err != nil {
			a.logger.Printf("[ERR] Failed to save snapshot: %v", err)
			continue
		}
		a.logger.Printf("[INFO] Created snapshot %d", id)

		// TODO - retain count plumbed in.
		if err := Rotate(a.librarian, 5); err != nil {
			a.logger.Printf("[ERR] Failed to rotate snapshots: %v", err)
			continue
		}
	}
}

func (a *Agent) syncService() error {
	service := &api.AgentServiceRegistration{
		ID:   "consul-snapshot",
		Name: "consul-snapshot",
	}
	if err := a.client.Agent().ServiceRegister(service); err != nil {
		return err
	}

	check := &api.AgentCheckRegistration{
		ID:        "consul-snapshot-ttl",
		Name:      "Consul Snapshot Agent TTL Check",
		Notes:     "This check is periodically updated as long as the agent is alive.",
		ServiceID: "consul-snapshot",
		AgentServiceCheck: api.AgentServiceCheck{
			TTL:    "10s",
			Status: api.HealthPassing,
			DeregisterCriticalServiceAfter: "60s",
		},
	}
	if err := a.client.Agent().CheckRegister(check); err != nil {
		return err
	}

	return nil
}

func (a *Agent) removeService() error {
	if err := a.client.Agent().ServiceDeregister("consul-snapshot"); err != nil {
		return err
	}
	return nil
}
