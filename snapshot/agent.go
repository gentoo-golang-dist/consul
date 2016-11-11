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

func (a *Agent) register(serviceID string) error {
	service := &api.AgentServiceRegistration{
		ID:   serviceID,
		Name: "consul-snapshot",
	}
	if err := a.client.Agent().ServiceRegister(service); err != nil {
		return err
	}

	return nil
}

func (a *Agent) Run(shutdownCh chan struct{}) error {
	// Do the initial service registration.
	serviceID := fmt.Sprintf("consul-snapshot:%s", a.id)
	if err := a.register(serviceID); err != nil {
		return err
	}

	// Run the agent's work routines.
	var wg sync.WaitGroup
	wrapAndGo := func(f func(string, chan struct{})) {
		wg.Add(1)
		go func() {
			f(serviceID, shutdownCh)
			wg.Done()
		}()
	}
	wrapAndGo(a.runRegister)
	wrapAndGo(a.runTTL)
	wrapAndGo(a.runSnapshots)
	a.logger.Printf("[INFO] Snapshot agent running")

	// Wait for shutdown.
	<-shutdownCh
	wg.Wait()

	// Clean up.
	if err := a.client.Agent().ServiceDeregister(serviceID); err != nil {
		return err
	}

	return nil
}

func (a *Agent) runRegister(serviceID string, shutdownCh chan struct{}) {
	for {
	REGISTER_CHECK:
		select {
		case <-shutdownCh:
			return

		case <-time.After(agentTTL):
			services, err := a.client.Agent().Services()
			if err != nil {
				a.logger.Printf("[ERR] Failed to check services (will retry): %v", err)
				time.Sleep(retryTime)
				goto REGISTER_CHECK
			}

			if _, ok := services[serviceID]; !ok {
				a.logger.Printf("[WARN] Service registration was lost, reregistering")
				if err := a.register(serviceID); err != nil {
					a.logger.Printf("[ERR] Failed to reregister service (will retry): %v", err)
					time.Sleep(retryTime)
					goto REGISTER_CHECK
				}
			}
		}
	}
}

func (a *Agent) runTTL(serviceID string, shutdownCh chan struct{}) {
	ttlID := fmt.Sprintf("%s:agent-ttl", serviceID)

REGISTER:
	select {
	case <-shutdownCh:
		return
	default:
	}

	// Perform an initial registration with retries.
	check := &api.AgentCheckRegistration{
		ID:        ttlID,
		Name:      "Consul Snapshot Agent Alive",
		Notes:     "This check is periodically updated as long as the agent is alive.",
		ServiceID: serviceID,
		AgentServiceCheck: api.AgentServiceCheck{
			TTL:    agentTTL.String(),
			Status: api.HealthPassing,
			DeregisterCriticalServiceAfter: "60s", // todo
		},
	}
	if err := a.client.Agent().CheckRegister(check); err != nil {
		a.logger.Printf("[ERR] Failed to register TTL check (will retry): %v", err)
		time.Sleep(retryTime)
		goto REGISTER
	}

	// Wait for the shutdown signal and poke the TTL check.
	for {
		select {
		case <-shutdownCh:
			return

		case <-time.After(agentTTL / 2):
			if err := a.client.Agent().UpdateTTL(ttlID, "", api.HealthPassing); err != nil {
				a.logger.Printf("[ERR] Failed to refresh agent TTL check (will reregister): %v", err)
				time.Sleep(retryTime)
				goto REGISTER
			}
		}
	}
}

func (a *Agent) snapshot(id SnapshotID) error {
	// TODO - stale
	snap, _, err := a.client.Snapshot().Save(nil)
	if err != nil {
		return err
	}
	defer snap.Close()

	if err := a.librarian.Create(id, snap); err != nil {
		return err
	}

	// TODO - retain count plumbed in.
	if err := Rotate(a.librarian, 5); err != nil {
		return err
	}

	return nil
}

func (a *Agent) runSnapshots(serviceID string, shutdownCh chan struct{}) {
	ttlID := fmt.Sprintf("%s:leader-ttl", serviceID)

	// Arrange to give up any held lock any time we exit the goroutine so
	// another agent can pick up without delay.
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
		// This is how the Lock() call lets us know that it quit because
		// we closed the shutdown channel.
		return
	}

	// Install a leader check that is healthy as long as we are taking
	// snapshots (we set this to 2X the interval). This also covers us if
	// this goroutine dies for some reason, so it's an active check. If this
	// fails and we lose leadership, it will remain failed until this agent
	// becomes leader again and tries taking snapshots.
	check := &api.AgentCheckRegistration{
		ID:        ttlID,
		Name:      "Consul Snapshot Agent Successful Snapshots",
		Notes:     "This check is periodically updated as long as the leader is successfully taking snapshots.",
		ServiceID: serviceID,
		AgentServiceCheck: api.AgentServiceCheck{
			TTL:    (2 * a.config.Interval).String(),
			Status: api.HealthPassing,
		},
	}
	if err := a.client.Agent().CheckRegister(check); err != nil {
		a.logger.Printf("[ERR] Failed to register TTL check (will give up leadership): %v", err)
		lock.Unlock()
		time.Sleep(retryTime)
		goto LEADER_WAIT
	}

	// We use this to immediately set the TTL check to warning if we get an
	// error taking a snapshot, giving operators some early feedback. We
	// need to make sure we don't keep setting it to warning, though, so that
	// we let it go critical on its own.
	var failures int

	// Run snapshots until we lose leadership or are shut down.
	a.logger.Printf("[INFO] Obtained leadership")
	for {
		// Try to take a snapshot.
		id := SnapshotID(time.Now().UTC().UnixNano())
		a.logger.Printf("[DEBUG] Starting snapshot %q...", id)
		if err := a.snapshot(id); err != nil {
			a.logger.Printf("[ERR] Snapshot %q failed (will retry at next interval): %v", id, err)
			if failures == 0 {
				if err := a.client.Agent().UpdateTTL(ttlID, "", api.HealthWarning); err != nil {
					a.logger.Printf("[ERR] Failed to set agent TTL check to warning (will give up leadership): %v", err)
					lock.Unlock()
					time.Sleep(retryTime)
					goto LEADER_WAIT
				}
			}
			failures++
		} else {
			a.logger.Printf("[INFO] Snapshot %q complete", id)
			if err := a.client.Agent().UpdateTTL(ttlID, "", api.HealthPassing); err != nil {
				a.logger.Printf("[ERR] Failed to refresh agent TTL check (will give up leadership): %v", err)
				lock.Unlock()
				time.Sleep(retryTime)
				goto LEADER_WAIT
			}
			failures = 0
		}

		// See if we have failed too many times.
		if failures > 3 { // todo
			a.logger.Printf("[WARN] Too many snapshot failures (will give up leadership)")
			lock.Unlock()
			time.Sleep(retryTime)
			goto LEADER_WAIT
		}

		// Wait for the next event.
		select {
		case <-time.After(a.config.Interval):
			// Loop and attempt a snapshot.
		case <-leaderCh:
			a.logger.Printf("[WARN] Lost leadership, stopping snapshots")
			goto LEADER_WAIT
		case <-shutdownCh:
			return
		}
	}
}
