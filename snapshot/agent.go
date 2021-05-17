// +build consulent

package snapshot

import (
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"sync"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/logging"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-uuid"
)

const (
	// agentTTL controls the TTL of the "agent alive" check, and also
	// determines how often we poll the agent to check on service
	// registration.
	agentTTL = 30 * time.Second

	// retryTime is used as a dead time before retrying a failed operation,
	// and is also used when trying to give up leadership to another
	// instance.
	retryTime = 10 * time.Second
)

// AgentConfig configures a snapshot agent.
type AgentConfig struct {
	// Interval is how often to take snapshots. If set to zero, then the
	// agent will take a single snapshot and then exit.
	Interval time.Duration

	// Retain is how many snapshots to keep with the given librarian. If
	// set to zero, then the agent will never delete any snapshots. This
	// is also used to regulate how quickly we delete old snapshots (we
	// delete 2X this value so that we don't delete in huge batches).
	Retain uint

	// AllowStale, if true, allows snapshots from non-leader servers.
	AllowStale bool

	// Service is the name to use when registering this agent as a Consul
	// service.
	Service string

	// DeregisterAfter controls how long the "agent alive" check can be in a
	// critical state before we let Consul deregister this agent. Setting
	// this to zero will disable automatic deregistration.
	DeregisterAfter time.Duration

	// LockKey is the prefix in Consul's key-value store to use for leader
	// election. This allows multiple instances of the agent to be run
	// simultaneously with one active and automatic failover.
	LockKey string

	// LockDelay is the delay applied before a lock can be reacquired
	LockDelay time.Duration

	// MaxFailures is the number of snapshot-related failures after which,
	// this agent will give up leadership and attempt to let another
	// instance take over. This allows an agent that is able to hold the
	// leader lock signal to others that it's in a degraded state.
	MaxFailures uint

	// LocalScratchPath is the directory to use to store temporary snapshots
	// before sending them off to the configured librarian. If not configured
	// the system temporary directory will be used (os.TempDir).
	LocalScratchPath string
}

// Agent is a snapshot agent that can run as a daemon or in a one-shot mode for
// batch jobs.
type Agent struct {
	// config is the configuration of the agent as given at create time.
	config *AgentConfig

	// logger is used to present information once the agent is running.
	logger hclog.Logger

	// client is used to interact with Consul to take snapshots.
	client *api.Client

	// librarian manages storage of snapshots.
	librarian Librarian

	// id is a UUID for this instance of the snapshot agent, which is used
	// for service registration to disambiguate different instances on the
	// same host.
	id string

	licenseManager *licensemanager.LicenseManager
}

// NewAgent returns a snapshot agent with the given configuration and
// dependencies.
func NewAgent(config *AgentConfig, logger hclog.Logger, client *api.Client, librarian Librarian) (*Agent, error) {
	// Override the temp license package for non-perpetual licenses to prevent running until the cluster is licensed
	tmpPkg := ""
	if !licensemanager.PerpetualTempLicense {
		tmpPkg = "none"
	}

	lcfg := licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Minute,
		TemporaryLicensePackage: tmpPkg,
	}

	lmgr := licensemanager.New(logger, &lcfg)
	_, err := lmgr.Configure("", nil, nil)
	if err != nil {
		return nil, err
	}
	agent := &Agent{
		config:         config,
		logger:         logger.Named(logging.Snapshot),
		client:         client,
		librarian:      librarian,
		licenseManager: lmgr,
	}

	// Generate a unique ID for this agent so we can disambiguate different
	// instances on the same host.
	agent.id, err = uuid.GenerateUUID()
	if err != nil {
		return nil, err
	}

	return agent, nil
}

// register is used to register this agent with Consul service discovery.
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

// Run is a long-lived routine that will take snapshots at the given
// interval until the shutdownCh is closed. This will block until that
// happens. It will perform leader election and register this agent with
// Consul's service discovery, with some associated health checks. If the
// interval is == 0 this will run once and exit without leader election or
// service registration.
func (a *Agent) Run(shutdownCh chan struct{}) error {
	go a.licenseManager.Run(&lib.StopChannelContext{StopCh: shutdownCh})
	if !licensemanager.PerpetualTempLicense {
		go a.licenseUpdater(shutdownCh)
		if a.waitForLicense(shutdownCh) {
			return nil
		}
	}

	// See if we can shortcut to one-shot mode.
	if a.config.Interval == 0 {
		return a.snapshotAndRotate()
	}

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
	go a.runCheckLicense(shutdownCh)
	wrapAndGo(a.runRegister)
	wrapAndGo(a.runTTL)
	wrapAndGo(a.runSnapshots)

	// Wait for shutdown.
	<-shutdownCh
	wg.Wait()

	// Clean up.
	if err := a.client.Agent().ServiceDeregister(serviceID); err != nil {
		return err
	}

	return nil
}

func (a *Agent) waitForLicense(shutdownCh chan struct{}) bool {
	licenseLogger := a.logger.Named(logging.License)
	// wait until we have a valid license
	lastLog := time.Now()

	licenseLogger.Info("Waiting for Automated Backups feature to become licensed")
	wait := time.Millisecond
	for {
		select {
		case <-time.After(wait):
			if a.licenseManager.HasFeature(license.FeatureAutoBackups) {
				licenseLogger.Info("Automated Backups feature is now licensed")
				return false
			}
			now := time.Now()
			if now.Sub(lastLog) > time.Minute {
				licenseLogger.Info("Waiting for Automated Backups feature to become licensed")
				lastLog = now
			}
			wait = time.Second * 7
		case <-shutdownCh:
			return true
		}
	}
}

func (a *Agent) licenseUpdater(shutdownCh chan struct{}) {
	licenseLogger := a.logger.Named(logging.License)
	lastSigned := ""
	op := a.client.Operator()
	waitTime := time.Millisecond
	for {
		select {
		case <-time.After(waitTime):
			signed, err := op.LicenseGetSigned(nil)
			if err != nil {
				licenseLogger.Error("Failed to get the license", "error", err)
				waitTime = time.Minute
			} else {
				if signed != lastSigned {
					_, err = a.licenseManager.SetLicense(signed)
					if err != nil {
						licenseLogger.Error("Failed to set the current license", "error", err)
					}
				}

				if a.licenseManager.HasFeature(license.FeatureAutoBackups) {
					waitTime = time.Minute * 10
				} else {
					waitTime = time.Minute
				}
			}
		case <-shutdownCh:
			return
		}
	}
}

func (a *Agent) runCheckLicense(shutdownCh chan struct{}) {
	licenseLogger := a.logger.Named(logging.License)
	lastLog := time.Now()
	valid := true
	for {
		select {
		case <-time.After(time.Second * 30):
			if !a.licenseManager.HasFeature(license.FeatureAutoBackups) {
				if valid {
					licenseLogger.Error("Automated Backups feature is no longer licensed")
					valid = false
				} else {
					now := time.Now()
					if now.Sub(lastLog) > time.Minute {
						licenseLogger.Error("Automated Backups feature is not licensed")
						lastLog = now
					}
				}
			} else if !valid {
				licenseLogger.Info("Automated Backups are now licensed")
				valid = true
			}
		case <-shutdownCh:
			return
		}
	}
}

// runRegister is a long-running goroutine that ensures this agent is registered
// with Consul's service discovery. It will run until the shutdownCh is closed.
func (a *Agent) runRegister(serviceID string, shutdownCh chan struct{}) {
	for {
	REGISTER_CHECK:
		select {
		case <-shutdownCh:
			return

		case <-time.After(agentTTL):
			services, err := a.client.Agent().Services()
			if err != nil {
				a.logger.Error("Failed to check services (will retry)", "error", err)
				time.Sleep(retryTime)
				goto REGISTER_CHECK
			}

			if _, ok := services[serviceID]; !ok {
				a.logger.Warn("Service registration was lost, reregistering")
				if err := a.register(serviceID); err != nil {
					a.logger.Error("Failed to reregister service (will retry)", "error", err)
					time.Sleep(retryTime)
					goto REGISTER_CHECK
				}
			}
		}
	}
}

// runTTL is a long-running goroutine that registers an "agent alive" TTL health
// check and services it periodically. It will run until the shutdownCh is closed.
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
			TTL:                            agentTTL.String(),
			Status:                         api.HealthPassing,
			DeregisterCriticalServiceAfter: a.config.DeregisterAfter.String(),
		},
	}
	if err := a.client.Agent().CheckRegister(check); err != nil {
		a.logger.Error("Failed to register TTL check (will retry)", "error", err)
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
				a.logger.Error("Failed to refresh agent TTL check (will reregister)", "error", err)
				time.Sleep(retryTime)
				goto REGISTER
			}
		}
	}
}

// runSnapshots is a long-running goroutine that will perform a leader election,
// register a "snapshots healthy" TTL check and periodically service it, and
// perform the actual snapshots. It will run until the shutdownCh is closed.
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
			a.logger.Error("Failed to set agent TTL check to critical", "error", err)
		}
		go a.monitorLeadershipTransfer(serviceID, shutdownCh)
	}

	// Wait to get the leader lock before running snapshots.
	a.logger.Info("Waiting to obtain leadership...")
	if lock == nil {
		var err error
		lock, err = a.client.LockOpts(&api.LockOptions{
			Key:         a.config.LockKey,
			SessionName: serviceID,
			LockDelay:   a.config.LockDelay,
		})
		if err != nil {
			a.logger.Error("Error trying to create leader lock (will retry)", "error", err)
			time.Sleep(retryTime)
			goto LEADER_WAIT
		}
	}

	leaderCh, err := lock.Lock(shutdownCh)
	if err != nil {
		if err == api.ErrLockHeld {
			a.logger.Error("Unable to use leader lock that was held previously and presumed lost, giving up the lock (will retry)", "error", err)
			lock.Unlock()
			time.Sleep(retryTime)
			goto LEADER_WAIT
		} else {
			a.logger.Error("Error trying to get leader lock (will retry)", "error", err)
			time.Sleep(retryTime)
			goto LEADER_WAIT
		}
	}
	if leaderCh == nil {
		// This is how the Lock() call lets us know that it quit because
		// we closed the shutdown channel.
		return
	}
	a.logger.Info("Obtained leadership")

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
			a.logger.Error("Failed to register TTL check (will give up leadership)", "error", err)
			lock.Unlock()
			time.Sleep(retryTime)
			goto LEADER_WAIT
		}
	}

	// We use this to decide when to give up, even if we have the leader
	// lock.
	var failures uint
	for {
		// Try to take a snapshot.
		a.logger.Debug("Taking a snapshot...")
		if err := a.snapshotAndRotate(); err != nil {
			a.logger.Error("Snapshot failed (will retry at next interval)", "error", err)
			failures++
		} else {
			if err := a.client.Agent().UpdateTTL(ttlID, "", api.HealthPassing); err != nil {
				a.logger.Error("Failed to refresh agent TTL check", "error", err)
				failures++
			} else {
				failures = 0
			}
		}

		// See if we have failed too many times.
		if failures > a.config.MaxFailures {
			a.logger.Warn("Too many snapshot failures (will give up leadership)")
			lock.Unlock()
			time.Sleep(retryTime)
			goto LEADER_WAIT
		}

		// Wait for the next event.
		select {
		case <-time.After(a.config.Interval):
			// Loop and attempt a snapshot.
		case <-leaderCh:
			a.logger.Warn("Lost leadership, stopping snapshots")
			goto LEADER_WAIT
		case <-shutdownCh:
			return
		}
	}
}

// snapshotAndRotate performs a single cycle of taking a snapshot and rotating
// it in to the library, and possibly deleting some old snapshots.
func (a *Agent) snapshotAndRotate() error {
	q := &api.QueryOptions{
		AllowStale: a.config.AllowStale,
	}

	snap, _, err := a.client.Snapshot().Save(q)
	if err != nil {
		return err
	}
	defer snap.Close()

	// Stream this snapshot to disk in the scratch space first.
	tmpFile, err := ioutil.TempFile(a.config.LocalScratchPath, "unverified-snapshot")
	if err != nil {
		return fmt.Errorf("could not open local scratch file for saving the unverified snapshot: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	if _, err := io.Copy(tmpFile, snap); err != nil {
		return fmt.Errorf("could not write local unverified snapshot: %v", err)
	}

	// Rewind file for verification.
	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := Verify(tmpFile); err != nil {
		return fmt.Errorf("snapshot verification failed: %v", err)
	}

	// Rewind file again, now to stream to the librarian.
	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		return err
	}

	id := SnapshotID(time.Now().UTC().UnixNano())
	if err := a.librarian.Create(id, tmpFile); err != nil {
		return err
	}
	if a.librarian.RotationEnabled() {
		a.logger.Info("Saved snapshot", "id", id)
	} else {
		a.logger.Info("Saved snapshot")
	}

	if a.config.Retain > 0 && a.librarian.RotationEnabled() {
		retain := int(a.config.Retain)
		n, err := Rotate(a.librarian, retain, 2*retain)
		if err != nil {
			return err
		}
		a.logger.Debug("Rotated snapshots", "number_deleted", n)
	}

	return nil
}

// hasCheck is a helper that queries the Consul agent and checks to see if it
// has the given check registered.
func (a *Agent) hasCheck(checkID string) bool {
	checks, err := a.client.Agent().Checks()
	if err != nil {
		a.logger.Error("Error trying to find existing check", "error", err)
		return false
	}

	_, ok := checks[checkID]
	return ok
}

// monitorLeadershipTransfer will deregister this agent's snapshot check once a new agent
// has acquired leadership
func (a *Agent) monitorLeadershipTransfer(serviceID string, shutdownCh chan struct{}) {
	for {
		select {
		case <-shutdownCh:
			return
		default:
		}

		kv, _, err := a.client.KV().Get("consul-snapshot/lock", nil)
		if err != nil {
			a.logger.Error("Error trying to fetch lock key", "error", err)
			time.Sleep(retryTime)
			continue
		}
		// If a session is present, someone holds the lock
		if kv.Session != "" {
			s, _, err := a.client.Session().Info(kv.Session, nil)
			if err != nil {
				a.logger.Error("Error trying to fetch lock session", "error", err)
				time.Sleep(retryTime)
				continue
			}
			if s.Name == serviceID {
				// Agent regained leadership, stop monitoring for transfer
				return
			}
			// A different service gained leadership, deregister our snapshot check if present
			cid := fmt.Sprintf("%s:snapshot-ttl", serviceID)
			if a.hasCheck(cid) {
				if err := a.client.Agent().CheckDeregister(cid); err != nil {
					a.logger.Error("Error deregistering snapshot check", "error", err)
					time.Sleep(retryTime)
					continue
				}
			}
			return
		}
	}
}
