package snapshot

import (
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/go-uuid"
)

const agentTTL = 30 * time.Second
const retryTime = 10 * time.Second

type AgentConfig struct {
	Interval time.Duration
	Stale    bool
}

type Agent struct {
	config    *AgentConfig
	logger    *log.Logger
	client    *api.Client
	id        string
	librarian Librarian
}

func NewAgent(config *AgentConfig, logger *log.Logger, client *api.Client) (*Agent, error) {
	agent := &Agent{
		config: config,
		logger: logger,
		client: client,
	}

	var err error
	agent.id, err = uuid.GenerateUUID()
	if err != nil {
		return nil, err
	}

	agent.librarian, err = NewFileLibrarian("/tmp/todo")
	if err != nil {
		return nil, err
	}

	return agent, nil
}

func (a *Agent) Run(shutdownCh chan struct{}) {
	var wg sync.WaitGroup
	wrapAndGo := func(f func(chan struct{})) {
		wg.Add(1)
		go func() {
			f(shutdownCh)
			wg.Done()
		}()
	}
	wrapAndGo(a.runRegistration)
	wrapAndGo(a.runSnapshots)
	a.logger.Printf("[INFO] Snapshot agent running")

	<-shutdownCh
	wg.Wait()
}

func (a *Agent) syncService(serviceID, ttlID string) error {
	service := &api.AgentServiceRegistration{
		ID:   serviceID,
		Name: "consul-snapshot",
	}
	if err := a.client.Agent().ServiceRegister(service); err != nil {
		return err
	}

	check := &api.AgentCheckRegistration{
		ID:        ttlID,
		Name:      "Consul Snapshot Agent TTL Check",
		Notes:     "This check is periodically updated as long as the agent is alive.",
		ServiceID: serviceID,
		AgentServiceCheck: api.AgentServiceCheck{
			TTL:    agentTTL.String(),
			Status: api.HealthPassing,
			DeregisterCriticalServiceAfter: "60s",
		},
	}
	if err := a.client.Agent().CheckRegister(check); err != nil {
		return err
	}

	return nil
}

func (a *Agent) runRegistration(shutdownCh chan struct{}) {
	serviceID := fmt.Sprintf("consul-snapshot:%s", a.id)
	ttlID := fmt.Sprintf("%s:agent-ttl", serviceID)
	a.logger.Printf("[DEBUG] Snapshot service ID is %q", serviceID)

REGISTER:
	select {
	case <-shutdownCh:
		return
	default:
	}

	// Perform an initial registration with retries.
	if err := a.syncService(serviceID, ttlID); err != nil {
		a.logger.Printf("[ERR] Failed to register service (will retry): %v", err)
		time.Sleep(retryTime)
		goto REGISTER
	}

	// Wait for the shutdown signal and poke the TTL check.
	for {
		select {
		case <-shutdownCh:
			goto CLEANUP

		case <-time.After(agentTTL / 2):
			if err := a.client.Agent().UpdateTTL(ttlID, "", api.HealthPassing); err != nil {
				a.logger.Printf("[ERR] Failed to refresh agent TTL check: %v", err)
			}
		}
	}

CLEANUP:
	if err := a.client.Agent().ServiceDeregister(serviceID); err != nil {
		a.logger.Printf("[ERR] Failed to deregister service: %v", err)
	}
}

func (a *Agent) runSnapshots(shutdownCh chan struct{}) {
	var lock *api.Lock
	defer func() {
		if lock != nil {
			lock.Unlock()
		}
	}()

LEADER_WAIT:
	select {
	case <-shutdownCh:
		return
	default:
	}

	// Wait to get the leader lock before running snapshots.
	a.logger.Printf("[INFO] Waiting to obtain leadership...")
	var err error
	lock, err = a.client.LockKey("todo")
	if err != nil {
		a.logger.Printf("[ERR] Error trying to create leader lock (will retry): %v", err)
		time.Sleep(retryTime)
		goto LEADER_WAIT
	}
	leaderCh, err := lock.Lock(shutdownCh)
	if err != nil {
		a.logger.Printf("[ERR] Error trying to get leader lock (will retry): %v", err)
		time.Sleep(retryTime)
		goto LEADER_WAIT
	}
	if leaderCh == nil {
		return
	}

	// Run snapshots until we lose leadership or are shut down.
	a.logger.Printf("[INFO] Obtained leadership, waiting to run first snapshot...")
	for {
		select {
		case <-time.After(a.config.Interval):
		case <-leaderCh:
			a.logger.Printf("[WARN] Lost leadership, stopping snapshots")
			goto LEADER_WAIT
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
