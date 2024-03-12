//go:build consulent

package snapshot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-multierror"
	"github.com/hashicorp/go-uuid"

	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/lib/retry"
	"github.com/hashicorp/consul/logging"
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

	// defaultLicensePollInterval is the amount of time between making
	// requests for an auto-retrieved license update when the previous
	// request was successful.
	defaultLicensePollInterval = 10 * time.Minute

	// defaultLicensePollIntervalErr is the amount of time between making
	// requests for an auto-retrieved license while the previous request
	// was erroring.
	defaultLicensePollIntervalErr = time.Minute

	// raftReplicationTimeout is the maximum amount of time we expect raft replication to take.
	raftReplicationTimeout = 2 * time.Second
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

	// Token is used to authorize the request to retrieve the license
	Token string

	// LicensePath is a path to the Consul Enterprise license to use for the
	// snapshot agent.
	LicensePath string

	// Build Date is the date the software was built (actually last git commit)
	BuildDate time.Time

	// Login is the configuration needed to log in with an auth method.
	Login LoginConfig

	// licensePollInterval determines how often we poll for the license when the
	// previous request was successful. This mainly just exists to make testing easier.
	licensePollInterval time.Duration

	// licensePollIntervalErr determines how often we poll for the license when
	// the previous request errored. This mainly just exists to make testing easier.
	licensePollIntervalErr time.Duration
}

type LoginConfig struct {
	AuthMethod      string
	BearerToken     string
	BearerTokenFile string
	Meta            map[string]string
}

func (l *LoginConfig) LoginParams() (*api.ACLLoginParams, error) {
	bearerToken := l.BearerToken
	if l.BearerTokenFile != "" {
		bearerTokenFileContents, err := os.ReadFile(l.BearerTokenFile)
		if err != nil {
			return nil, err
		}
		bearerToken = string(bearerTokenFileContents)
	}

	return &api.ACLLoginParams{
		AuthMethod:  l.AuthMethod,
		BearerToken: bearerToken,
		Meta:        l.Meta,
	}, nil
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

	// clientConfig is the config for the Consul API client.
	clientConfig *api.Config

	// librarians manages storage of snapshots.
	librarians []Librarian

	// id is a UUID for this instance of the snapshot agent, which is used
	// for service registration to disambiguate different instances on the
	// same host.
	id string

	licenseManager *licensemanager.LicenseManager
}

// NewAgent returns a snapshot agent with the given configuration and
// dependencies.
func NewAgent(config *AgentConfig, logger hclog.Logger, client *api.Client, clientConfig *api.Config, librarians []Librarian) (*Agent, error) {
	lmgr, err := licensemanager.New(logger, &licensemanager.LicensingConfig{
		ExpirationCheckInterval: time.Minute,
		BuildDate:               config.BuildDate,
	})

	if err != nil {
		return nil, fmt.Errorf("error creating license manager: %w", err)
	}

	if config.licensePollInterval == 0 {
		config.licensePollInterval = defaultLicensePollInterval
	}
	if config.licensePollIntervalErr == 0 {
		config.licensePollIntervalErr = defaultLicensePollIntervalErr
	}

	agent := &Agent{
		config:         config,
		logger:         logger.Named(logging.Snapshot),
		client:         client,
		clientConfig:   clientConfig,
		librarians:     librarians,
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
func (a *Agent) Run(ctx context.Context) error {
	selfShutdownCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Check if auth method is provided. If it is, we need to first log in to get the token.
	if a.config.Login.AuthMethod != "" {
		a.logger.Debug("Logging in with auth method", "name", a.config.Login.AuthMethod)
		waiter := retry.Waiter{
			MinFailures: 1,
			MinWait:     1 * time.Second,
			MaxWait:     5 * time.Minute,
			Jitter:      retry.NewJitter(20),
		}

		// Give 5 minutes to log in, in case it takes a while for Consul servers
		// to establish leadership and become healthy.
		loginTimeoutCtx, cancel := context.WithTimeout(selfShutdownCtx, 5*time.Minute)
		defer cancel()
		var token *api.ACLToken
		err := waiter.RetryLoop(loginTimeoutCtx, func() error {
			loginParams, err := a.config.Login.LoginParams()
			if err != nil {
				return err
			}
			token, _, err = a.client.ACL().Login(loginParams, nil)
			if err != nil {
				a.logger.Error("Error logging in to Consul; retrying", "err", err)
				return err
			}
			a.clientConfig.Token = token.SecretID

			return nil
		})
		if err != nil {
			a.logger.Error("error logging in to Consul", "err", err)
			return err
		}
		// A workaround to check that the ACL token is replicated to other Consul servers.
		//
		// If this snapshot agent is talking to a follower instead of a leader, the follower may not yet have the token
		// we obtained above to talk to the API. If that is the case, we will see ACL not found errors trying to register
		// the snapshot agent as a service in consul.
		//
		// To help with that, we try to first read the token in the stale consistency mode until we
		// get a successful response. This should not take more than 100ms because raft replication
		// should in most cases take less than that (see https://www.consul.io/docs/install/performance#read-write-tuning)
		// but we set the timeout to 2s to be sure.
		a.logger.Debug("Checking that the ACL token exists when reading it in the stale consistency mode")
		tokenReadCtx, cancel := context.WithTimeout(selfShutdownCtx, raftReplicationTimeout)
		defer cancel()
		err = waiter.RetryLoop(tokenReadCtx, func() error {
			_, _, err = a.client.ACL().TokenReadSelf(&api.QueryOptions{AllowStale: true, Token: token.SecretID})
			if err != nil {
				a.logger.Error("Unable to read ACL token; retrying", "err", err)
				return err
			}
			return nil
		})
		if err != nil {
			a.logger.Error("Unable to read ACL token from a Consul server; "+
				"please check that your server cluster is healthy", "err", err)
			return err
		}

		a.logger.Info("Successfully logged in to Consul with auth method", "name", a.config.Login.AuthMethod)

		// Make sure we log out when we exit.
		defer func() {
			_, err = a.client.ACL().Logout(nil)
			if err != nil {
				a.logger.Error("error logging out of Consul", "err", err)
			}
		}()

		// Overwrite the client with the new token.
		a.client, err = api.NewClient(a.clientConfig)
		if err != nil {
			a.logger.Error("error creating new API client for Consul", "err", err)
			return err
		}
	}

	// attempt to load a license via configuration
	lic, err := licensemanager.LoadLicense(a.config.LicensePath)
	if err != nil {
		return fmt.Errorf("error loading the license: %w", err)
	}

	// If there wasn't a license path given in the config or via an environment
	// variable, then we must
	// retrieve one from the server (and start the licenseUpdater routine below to
	// keep it fresh).
	haveLocalLicense := lic != ""

	if !haveLocalLicense {
		// retrieve license now
		timeoutCtx, cancel := context.WithTimeout(selfShutdownCtx, 5*time.Minute)
		defer cancel()

		lic, err = a.retrieveLicense(timeoutCtx)
		if err != nil {
			return err
		}
	}

	// configure the license manager with the retrieved license and a
	// callback that will cause snapshot agent shutdown if the
	// license termination time is reached.
	_, err = a.licenseManager.Configure(lic, func(licenseErr error) {
		a.logger.Error("license error", "error", licenseErr)
		cancel()
	}, nil)
	if err != nil {
		return fmt.Errorf("error configuring license manager: %w", err)
	}

	// This is more of a fail safe than something that actually should be required. At the time
	// of transitioning from the legacy pro/premium packages over to platform + modules licensing
	// we made the auto-backups feature part of the platform licensing. Therefore every valid
	// consul enterprise license should get this feature. As such the feature check is still
	// performed to ensure the feature isn't explicitly removed which is technically a capability
	// of our licensing. However that should be such an extreme edge case I didn't think it was
	// necessary to put this into the loop that may be waiting to retrieve a suitable license
	// from the connected agent.
	if err := a.licenseManager.FeatureCheck(license.FeatureAutoBackups, false, false); err != nil {
		return fmt.Errorf("configured license doesn't enable the required features: %w", err)
	}

	// run the license manager go routines
	go a.licenseManager.Run(selfShutdownCtx)
	if !haveLocalLicense {
		a.logger.Debug("starting background license updating")
		// run a go routine to update our license periodically
		// if our initial license was retrieved from the agent
		go a.licenseUpdater(selfShutdownCtx)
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
	wrapAndGo := func(f func(context.Context, string)) {
		wg.Add(1)
		go func() {
			f(selfShutdownCtx, serviceID)
			wg.Done()
		}()
	}
	go a.runCheckLicense(selfShutdownCtx)
	wrapAndGo(a.runRegister)
	wrapAndGo(a.runTTL)
	wrapAndGo(a.runSnapshots)

	// Wait for shutdown.
	<-selfShutdownCtx.Done()
	wg.Wait()

	// Clean up.
	if err := a.client.Agent().ServiceDeregister(serviceID); err != nil {
		return err
	}

	return nil
}

// retrieveLicense will attempt to retrieve the license from the connected
// agent with exponential backoff. It continues until a license is retrieved
// or the context is cancelled.
func (a *Agent) retrieveLicense(ctx context.Context) (string, error) {
	waiter := &retry.Waiter{
		MinFailures: 1,
		MaxWait:     30 * time.Second,
		Jitter:      retry.NewJitter(25),
	}

	waiter.Reset()
	for {
		if err := waiter.Wait(ctx); err != nil {
			a.logger.Info("interrupted while waiting to retrieve the license", "err", err)
			return "", err
		}

		signed, err := a.client.Operator().LicenseGetSigned(nil)
		if err == nil {
			return signed, nil
		}
		var statusErr api.StatusError
		if errors.As(err, &statusErr) && statusErr.Code == http.StatusForbidden {
			return "", err
		}

		a.logger.Error("error retrieving the license", "error", err)
	}
}

// licenseUpdater is a background go routine to update the license
// as the license is updated on the servers. During normal operation
// it will fetch the license every 10m. In periods of having an
// expired license or other errors it will check every minute. The
// assumption is that less than 10 of these will be running in each
// DC so the overhead of doing a non-scaled poll should be low.
func (a *Agent) licenseUpdater(ctx context.Context) {
	licenseLogger := a.logger.Named(logging.License)
	lastSigned := a.licenseManager.SignedLicense()
	op := a.client.Operator()
	waitTime := a.config.licensePollInterval
	for {
		select {
		case <-time.After(waitTime):
			licenseLogger.Debug("checking for new license")
			signed, err := op.LicenseGetSigned(nil)
			if err != nil {
				licenseLogger.Error("Failed to get the license", "error", err)
				waitTime = a.config.licensePollIntervalErr
			} else {
				if signed != lastSigned {
					licenseLogger.Debug("retrieved new license")
					_, err = a.licenseManager.SetLicense(signed)
					if err != nil {
						licenseLogger.Error("Failed to set the current license", "error", err)
					}
				} else {
					licenseLogger.Debug("license unchanged")
				}

				if a.licenseManager.HasFeature(license.FeatureAutoBackups) {
					waitTime = a.config.licensePollInterval
				} else {
					waitTime = a.config.licensePollIntervalErr
				}
			}
		case <-ctx.Done():
			return
		}
	}
}

// runCheckLicense is a background routine to periodically check
// if the automated-backups feature is still licensed.
func (a *Agent) runCheckLicense(ctx context.Context) {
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
		case <-ctx.Done():
			return
		}
	}
}

// runRegister is a long-running goroutine that ensures this agent is registered
// with Consul's service discovery. It will run until the shutdownCh is closed.
func (a *Agent) runRegister(ctx context.Context, serviceID string) {
	for {
	REGISTER_CHECK:
		select {
		case <-ctx.Done():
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
func (a *Agent) runTTL(ctx context.Context, serviceID string) {
	ttlID := fmt.Sprintf("%s:agent-ttl", serviceID)

REGISTER:
	select {
	case <-ctx.Done():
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
		case <-ctx.Done():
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
func (a *Agent) runSnapshots(ctx context.Context, serviceID string) {
	// Arrange to give up any held lock any time we exit the goroutine so
	// another agent can pick up without delay.
	var lock *api.Lock
	defer func() {
		if lock != nil {
			lock.Unlock()
		}
	}()

	monitorLeadershipTransferGroup := singleflight.Group{}
LEADER_WAIT:
	select {
	case <-ctx.Done():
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
		monitorLeadershipTransferGroup.DoChan(serviceID, func() (interface{}, error) {
			a.monitorLeadershipTransfer(ctx, serviceID, a.config.LockKey)
			return nil, nil
		})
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

	leaderCh, err := lock.Lock(ctx.Done())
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

	// We use this to decide when to give up, even if we have the leader lock.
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
		case <-ctx.Done():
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

	snapReader, _, err := a.client.Snapshot().Save(q)
	if err != nil {
		return err
	}
	defer snapReader.Close()

	// Stream this snapshot to disk in the scratch space first.
	tmpFile, err := os.CreateTemp(a.config.LocalScratchPath, "unverified-snapshot")
	if err != nil {
		return fmt.Errorf("could not open local scratch file for saving the unverified snapshot: %v", err)
	}
	defer os.Remove(tmpFile.Name())

	if _, err = io.Copy(tmpFile, snapReader); err != nil {
		return fmt.Errorf("could not write local unverified snapshot: %v", err)
	}

	// Rewind file for verification.
	if _, err = tmpFile.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err = Verify(tmpFile); err != nil {
		return fmt.Errorf("snapshot verification failed: %v", err)
	}

	id := SnapshotID(time.Now().UTC().UnixNano())
	var merr *multierror.Error

	// Write snapshot to each librarian destination
	for _, librarian := range a.librarians {
		// Rewind file to playback to each librarian
		if _, err = tmpFile.Seek(0, io.SeekStart); err != nil {
			return err
		}

		// isolate success of each librarian so that a failure in one
		// doesn't prevent the others from being written to
		if err := a.snapshotSingleDestination(librarian, tmpFile, id); err != nil {
			merr = multierror.Append(merr, fmt.Errorf("librarian %v: %s", librarian, err.Error()))
		}
	}
	return merr.ErrorOrNil()
}

func (a *Agent) snapshotSingleDestination(librarian Librarian, tmpFile *os.File, id SnapshotID) error {
	if err := librarian.Create(id, tmpFile); err != nil {
		return err
	}

	if librarian.RotationEnabled() {
		a.logger.Info("Saved snapshot", "id", id)
	} else {
		a.logger.Info("Saved snapshot")
	}

	if a.config.Retain > 0 && librarian.RotationEnabled() {
		retain := int(a.config.Retain)
		n, err := Rotate(librarian, retain, 2*retain)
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
func (a *Agent) monitorLeadershipTransfer(ctx context.Context, serviceID string, key string) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		kv, _, err := a.client.KV().Get(key, nil)
		if err != nil {
			a.logger.Error("Error trying to fetch lock key", "error", err)
			time.Sleep(retryTime)
			continue
		}
		if kv == nil {
			a.logger.Error("Error trying to fetch lock key", "error", "lock key not found")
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
			if s == nil {
				a.logger.Error("Error trying to fetch lock session", "error", "session not found")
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
