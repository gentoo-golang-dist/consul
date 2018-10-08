// +build ent

package consul

import (
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/connect/ca"
	"github.com/hashicorp/consul/agent/structs"
)

// maxRootWatchRetry is the maximum time to wait between failed CA root
// queries when backing off.
var maxRootWatchRetry = 256

// initializeCA sets up the CA provider when gaining leadership, either bootstrapping
// the CA if this is the primary DC or making a remote RPC for intermediate signing
// if this is a secondary DC.
func (s *Server) initializeCA() error {
	// Bail if connect isn't enabled.
	if !s.config.ConnectEnabled {
		return nil
	}

	conf, err := s.initializeCAConfig()
	if err != nil {
		return err
	}

	// Initialize the provider based on the current config.
	provider, err := s.createCAProvider(conf)
	if err != nil {
		return err
	}

	// If this isn't the primary DC, run the secondary DC routine.
	if s.config.PrimaryDatacenter != s.config.Datacenter {
		// Get the root CA to see if we need to refresh our intermediate.
		args := structs.DCSpecificRequest{
			Datacenter: s.config.PrimaryDatacenter,
		}
		var roots structs.IndexedCARoots
		if err := s.forwardDC("ConnectCA.Roots", s.config.PrimaryDatacenter, &args, &roots); err != nil {
			return err
		}

		if roots.TrustDomain == "" {
			return fmt.Errorf("trust domain from primary datacenter is not initialized")
		}
		clusterID := strings.Split(roots.TrustDomain, ".")[0]

		// Configure the CA provider and initialize the intermediate certificate if necessary.
		if err := provider.Configure(clusterID, false, conf.Config); err != nil {
			return fmt.Errorf("error configuring provider: %v", err)
		}
		if err := s.initializeSecondaryCA(provider, roots); err != nil {
			return err
		}

		s.logger.Printf("[INFO] connect: initialized secondary datacenter CA with provider %q", conf.Provider)
		return nil
	}

	return s.initializeRootCA(provider, conf)
}

// initializeSecondaryCA runs the routine for generating an intermediate CA CSR and getting
// it signed by the primary DC if the root CA of the primary DC has changed since the last
// intermediate.
func (s *Server) initializeSecondaryCA(provider ca.Provider, roots structs.IndexedCARoots) error {
	activeIntermediate, err := provider.ActiveIntermediate()
	if err != nil {
		return err
	}

	var storedRootID string
	if activeIntermediate != "" {
		storedRoot, err := provider.ActiveRoot()
		if err != nil {
			return err
		}

		storedRootID, err = connect.CalculateCertFingerprint(storedRoot)
		if err != nil {
			return fmt.Errorf("error parsing root fingerprint: %v, %#v", err, roots)
		}
	}

	var newActiveRoot *structs.CARoot
	for _, root := range roots.Roots {
		if root.ID == roots.ActiveRootID && root.Active {
			newActiveRoot = root
			break
		}
	}
	if newActiveRoot == nil {
		return fmt.Errorf("primary datacenter does not have an active root CA for Connect")
	}

	// Update the roots list in the state store if there's a new active root.
	state := s.fsm.State()
	_, activeRoot, err := state.CARootActive(nil)
	if err != nil {
		return err
	}
	if activeRoot == nil || activeRoot.ID != newActiveRoot.ID {
		idx, oldRoots, err := state.CARoots(nil)
		if err != nil {
			return err
		}

		// Copy the root list and append the new active root, updating the old root
		// with the time it was rotated out.
		var newRoots structs.CARoots
		for _, r := range oldRoots {
			newRoot := *r
			if newRoot.Active {
				newRoot.Active = false
				newRoot.RotatedOutAt = time.Now()
			}
			newRoots = append(newRoots, &newRoot)
		}
		newRoots = append(newRoots, newActiveRoot)

		args := &structs.CARequest{
			Op:    structs.CAOpSetRoots,
			Index: idx,
			Roots: newRoots,
		}
		resp, err := s.raftApply(structs.ConnectCARequestType, &args)
		if err != nil {
			return err
		}
		if respErr, ok := resp.(error); ok {
			return respErr
		}

		s.logger.Printf("[INFO] connect: updated root certificates from primary datacenter")
	}

	// Get a signed intermediate from the primary DC if the provider
	// hasn't been initialized yet or if the primary's root has changed.
	if activeIntermediate == "" || storedRootID != roots.ActiveRootID {
		csr, err := provider.GenerateIntermediateCSR()
		if err != nil {
			return err
		}

		// Get the signed CSR
		args := structs.CASignRequest{
			Datacenter:   "dc1",
			CSR:          csr,
			WriteRequest: structs.WriteRequest{Token: s.config.ConnectReplicationToken},
		}
		var intermediatePEM string
		if err := s.forwardDC("ConnectCA.SignIntermediate", s.config.PrimaryDatacenter, &args, &intermediatePEM); err != nil {
			return err
		}

		if err := provider.SetIntermediate(intermediatePEM, newActiveRoot.RootCert); err != nil {
			return err
		}

		s.logger.Printf("[INFO] connect: received new intermediate certificate from primary datacenter")
	}

	s.setCAProvider(provider, nil)
	return nil
}

// startEnterpriseLeader starts enterprise-specific leader routines.
func (s *Server) startEnterpriseLeader() {
	s.enterpriseLeaderLock.Lock()
	defer s.enterpriseLeaderLock.Unlock()

	if s.enterpriseLeaderEnabled {
		return
	}

	s.enterpriseLeaderCh = make(chan struct{})

	go s.secondaryCARootWatch()

	s.enterpriseLeaderEnabled = true
}

// secondaryCARootWatch maintains a blocking query to the primary datacenter's
// ConnectCA.Roots endpoint to monitor when it needs to request a new signed
// intermediate certificate.
func (s *Server) secondaryCARootWatch() {
	if s.config.Datacenter == s.config.PrimaryDatacenter {
		return
	}

	args := structs.DCSpecificRequest{
		Datacenter: s.config.PrimaryDatacenter,
	}

	var failedAttempts uint
	for {
		select {
		case <-s.enterpriseLeaderCh:
			return
		default:
		}
		if (1 << failedAttempts) < maxRootWatchRetry {
			failedAttempts++
		}
		retryTime := (1 << failedAttempts) * time.Second

		var roots structs.IndexedCARoots
		if err := s.forwardDC("ConnectCA.Roots", s.config.PrimaryDatacenter, &args, &roots); err != nil {
			s.logger.Printf("[ERR] connect: error making RPC to primary datacenter for CA roots: %v", err)
			time.Sleep(retryTime)
			continue
		}

		// Run the secondary CA init routine to see if we need to request a new
		// intermediate.
		provider, _ := s.getCAProvider()
		if err := s.initializeSecondaryCA(provider, roots); err != nil {
			s.logger.Printf("[ERR] connect: error running secondary CA initialization: %v", err)
			time.Sleep(retryTime)
			continue
		}

		// Reset the failed attempts after a successful run.
		failedAttempts = 0
		args.QueryOptions.MinQueryIndex = roots.QueryMeta.Index
	}
}

// stopEnterpriseLeader stops enterprise-specific leader functions.
func (s *Server) stopEnterpriseLeader() {
	s.enterpriseLeaderLock.Lock()
	defer s.enterpriseLeaderLock.Unlock()

	if !s.enterpriseLeaderEnabled {
		return
	}

	close(s.enterpriseLeaderCh)
	s.enterpriseLeaderEnabled = false
}
