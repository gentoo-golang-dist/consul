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
	Interval   time.Duration
	Retain     int
	AllowStale bool

	Service         string
	DeregisterAfter time.Duration

	LockKey     string
	MaxFailures int
}

type Agent struct {
	config    *AgentConfig
	logger    *log.Logger
	client    *api.Client
	librarian Librarian
	id        string
}

func NewAgent(config *AgentConfig, logger *log.Logger, client *api.Client, librarian Librarian) (*Agent, error) {
	agent := &Agent{
		config:    config,
		logger:    logger,
		client:    client,
		librarian: librarian,
	}

	// Generate a unique ID for this agent so we can disambiguate different
	// instances on the same machine.
	var err error
	agent.id, err = uuid.GenerateUUID()
	if err != nil {
		return nil, err
	}

	return agent, nil
}

func (a *Agent) register(serviceID string) error {
	service := &api.AgentServiceRegistration{
		ID:   serviceID,
		Name: a.config.Service,
	}
	if err := a.client.Agent().ServiceRegister(service); err != nil {
		return err
	}

	return nil
}

func (a *Agent) Run(shutdownCh chan struct{}) error {
	// Do the initial service registration.
	serviceID := fmt.Sprintf("%s:%s", a.config.Service, a.id)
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

func (a *Agent) RunOnce() error {
	id := SnapshotID(time.Now().UTC().UnixNano())
	if err := a.snapshotAndRotate(id); err != nil {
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
			DeregisterCriticalServiceAfter: a.config.DeregisterAfter.String(),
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

func (a *Agent) snapshotAndRotate(id SnapshotID) error {
	q := &api.QueryOptions{
		AllowStale: a.config.AllowStale,
	}

	snap, _, err := a.client.Snapshot().Save(q)
	if err != nil {
		return err
	}
	defer snap.Close()

	if err := a.librarian.Create(id, snap); err != nil {
		return err
	}
	a.logger.Printf("[INFO] Saved snapshot %q", id)

	if a.config.Retain > 0 {
		n, err := Rotate(a.librarian, a.config.Retain)
		if err != nil {
			return err
		}
		a.logger.Printf("[DEBUG] Rotated snapshots (deleted %d old snapshot)", n)
	}

	return nil
}

func (a *Agent) hasCheck(checkID string) bool {
	checks, err := a.client.Agent().Checks()
	if err != nil {
		a.logger.Printf("[ERR] Error trying to find existing check: %v", err)
		return false
	}

	_, ok := checks[checkID]
	return ok
}

func (a *Agent) runSnapshots(serviceID string, shutdownCh chan struct{}) {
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

	// If there's an existing TTL check, set it to critical immediately
	// since we lost leadership. If any of this fails we move on, since
	// it's a TTL check, so it should fail on its own.
	ttlID := fmt.Sprintf("%s:snapshot-ttl", serviceID)
	if a.hasCheck(ttlID) {
		if err := a.client.Agent().UpdateTTL(ttlID, "", api.HealthCritical); err != nil {
			a.logger.Printf("[ERR] Failed to set agent TTL check to critical: %v", err)
		}
	}

	// Wait to get the leader lock before running snapshots.
	a.logger.Printf("[INFO] Waiting to obtain leadership...")
	lock, err := a.client.LockKey(a.config.LockKey)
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
	a.logger.Printf("[INFO] Obtained leadership")

	// Install a leader check that is healthy as long as we are taking
	// snapshots (we set this to 2X the interval). This also covers us if
	// this goroutine dies for some reason, so it's an active check. If this
	// fails and we lose leadership, it will be marked critical immediately
	// and remain critical until this agent becomes leader again and tries
	// taking snapshots.
	if !a.hasCheck(ttlID) {
		check := &api.AgentCheckRegistration{
			ID:        ttlID,
			Name:      "Consul Snapshot Agent Saving Snapshots",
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
	}

	// We use this to decide when to give up, even if we have the leader
	// lock.
	var failures int
	for {
		// Try to take a snapshot.
		id := SnapshotID(time.Now().UTC().UnixNano())
		if err := a.snapshotAndRotate(id); err != nil {
			a.logger.Printf("[ERR] Snapshot %q failed (will retry at next interval): %v", id, err)
			failures++
		} else {
			if err := a.client.Agent().UpdateTTL(ttlID, "", api.HealthPassing); err != nil {
				a.logger.Printf("[ERR] Failed to refresh agent TTL check: %v", err)
				failures++
			} else {
				failures = 0
			}
		}

		// See if we have failed too many times.
		if failures > a.config.MaxFailures {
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
