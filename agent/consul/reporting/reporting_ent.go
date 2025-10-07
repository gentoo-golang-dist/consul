//go:build consulent

package reporting

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/licensemanager"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	consulversion "github.com/hashicorp/consul/version"
	c "github.com/hashicorp/go-census/v2"
	cexporter "github.com/hashicorp/go-census/v2/exporter"
	csnap "github.com/hashicorp/go-census/v2/snapshot"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-retryablehttp"
	clex "github.com/hashicorp/licensingexporter/v2"
)

const (
	OptOutLicenseReportingEnvVar = "OPTOUT_LICENSE_REPORTING"
)

const (
	// Metadata keys
	BillingStartDate = "billing_start"
	ClusterId        = "cluster_id"
	// Metric names
	BillableServiceInstances = "consul.billable.service_instances"
	BillableNodes            = "consul.billable.nodes"
)

type EntDeps struct {
	LicenseManager *licensemanager.LicenseManager
	CAgent         *c.Agent
}

func (rm *ReportingManager) initEnterpriseReporting(entDeps EntDeps) error {
	if entDeps.LicenseManager == nil {
		rm.logger.Error("ent deps does not include an initialized license manager")
		return fmt.Errorf("ent deps does not include an initialized license manager")
	}
	rm.logger.Debug("initialized enterprise reporting manager with license manager")
	rm.LicenseManager = entDeps.LicenseManager
	return nil
}

func getProcessID(server ServerDelegate) (string, error) {
	processID, err := server.GetSystemMetadata(SystemMetadataReportingProcessID)
	if err != nil {
		return "", err
	}
	if processID == "" {
		var cProcessID c.ProcessID
		cProcessID, err = c.NewProcessID(processID)
		if err != nil {
			return "", err
		}

		processID = string(cProcessID)
		err = server.SetSystemMetadataKey(SystemMetadataReportingProcessID, processID)
	}
	return processID, err
}

func (rm *ReportingManager) StartReportingAgent() error {
	rm.Lock()
	defer rm.Unlock()

	if !rm.server.IsLeader() || rm.CAgent != nil {
		return nil
	}

	lic, _ := rm.LicenseManager.License()
	if lic != nil {
		rm.customerID = lic.CustomerID
	}

	metadata := make(map[string]string)
	metadata[ClusterId] = rm.clusterId
	metadata[BillingStartDate] = lic.StartTime.Format(time.RFC3339)

	exporter, err := setUpLicenseExporter(lic, rm.logger)
	if err != nil {
		rm.logger.Error("could not instantiate reporting exporter", "error", err)
		return err
	}

	processID, err := getProcessID(rm.server)
	if err != nil {
		rm.logger.Error("could not generate process id", "error", err)
		return err
	}

	err = rm.setUpReportingAgent(rm.autoReporting, lic.LicenseID, metadata, exporter, processID, rm.logger)
	if err != nil {
		rm.logger.Error("could not instantiate reporting agent", "error", err)
		return err
	}
	rm.logger.Info("reporting agent is started")

	go rm.bootstrapInitialMetrics()
	return nil
}

func (rm *ReportingManager) bootstrapInitialMetrics() {
	timeout := rm.initialMetricsTimeout
	if timeout <= 0 {
		rm.logger.Debug("initial metrics bootstrap disabled")
		return
	}

	interval := rm.initialMetricsRetryInterval
	if interval <= 0 {
		interval = defaultInitialMetricsRetryInterval
	}

	deadline := time.Now().Add(timeout)

	rm.logger.Debug("writing initial metrics for reporting store so they are available for first export")

	for time.Now().Before(deadline) {
		if !rm.server.IsLeader() {
			rm.logger.Debug("skipping initial metrics bootstrap; server is no longer leader")
			return
		}

		agent := rm.currentAgent()
		if agent == nil {
			rm.logger.Debug("skipping initial metrics bootstrap; reporting agent stopped before metrics export")
			return
		}

		if err := rm.writeMetricsWithAgent(agent); err == nil {
			rm.logger.Info("exported initial metrics")
			return
		} else {
			rm.logger.Debug("initial metrics not yet available; retrying", "error", err, "next_retry", interval)
		}
		time.Sleep(interval)
	}

	if !rm.server.IsLeader() {
		rm.logger.Debug("skipping initial metrics bootstrap after timeout; server is no longer leader")
		return
	}

	if rm.currentAgent() == nil {
		rm.logger.Debug("skipping initial metrics bootstrap after timeout; reporting agent stopped before metrics export")
		return
	}

	if err := rm.writeMetrics(); err != nil {
		rm.logger.Warn("timed out waiting to write initial metrics for reporting store", "timeout", timeout, "last_error", err)
		return
	}

	rm.logger.Info("exported initial metrics")
}

func (rm *ReportingManager) currentAgent() *c.Agent {
	rm.RLock()
	defer rm.RUnlock()
	return rm.CAgent
}

func setUpLicenseExporter(lic *license.License, logger hclog.Logger) (*clex.Exporter, error) {
	logger.Debug("setting up license exporter")
	exporterCfg := clex.Config{
		License: *lic.License,
		Logger:  logger,
		AuditConfig: clex.AuditConfig{
			UseDefaultLogger: true,
		},
	}

	// create the license exporter
	return clex.New(exporterCfg)
}

func getLicenseExporters(exporter cexporter.Exporter) map[string]cexporter.Config {
	return map[string]cexporter.Config{
		"licensing": {
			Schedule: cexporter.Schedule{
				Name:     "auto-license-reporting-export",
				Interval: 24 * time.Hour,
			},
			Exporter: exporter,
			Enabled:  true,
		},
	}
}

func (rm *ReportingManager) setUpReportingAgent(autoReportingEnabled bool, licId string, metadata map[string]string, exporter cexporter.Exporter, processID string, logger hclog.Logger) error {
	var err error
	// create reporting configuration
	rm.logger.Debug("setting up reporting agent", "auto_reporting", autoReportingEnabled, "license_id", licId, "process_id", processID, "metadata", metadata)
	reportingCfg := c.Config{
		LicenseID:      licId,
		ProcessIDULID:  processID,
		Metadata:       metadata,
		ProductVersion: consulversion.GetHumanVersion(),
		Schema:         license.NewCensusSchema(),
	}

	if autoReportingEnabled {
		rm.logger.Info("Census auto reporting is enabled. Reporting agent will collect metrics and export usage metrics to HashiCorp daily.")
		reportingCfg.Exporters = getLicenseExporters(exporter)
	} else {
		rm.logger.Info("Census auto reporting is disabled. Reporting agent will collect metrics but will not export usage metrics to HashiCorp")
	}

	rm.CAgent, err = c.New(reportingCfg, c.WithLogger(logger))
	return err
}

func (rm *ReportingManager) StopReportingAgent() error {
	rm.Lock()
	defer rm.Unlock()

	if rm.CAgent == nil {
		return nil
	}

	err := rm.CAgent.Shutdown()
	if err != nil {
		rm.logger.Error("failed to shutdown reporting agent", "error", err)
		return err
	}
	rm.CAgent = nil
	rm.logger.Info("reporting agent was shut down")

	return nil
}

func ParseReportingConfigEnvVar() *bool {
	if os.Getenv(OptOutLicenseReportingEnvVar) == "" {
		return nil
	}

	envVar, err := strconv.ParseBool(os.Getenv(OptOutLicenseReportingEnvVar))

	if err != nil {
		return nil
	}

	// when opted out of reporting return false
	enabled := !envVar

	return &enabled
}

func (rm *ReportingManager) RunMetricsWriter(ctx context.Context) {
	rm.logger.Trace("Starting reporting background routine")
	ticker := time.NewTicker(rm.tickerInterval)
	for {
		select {
		case <-ctx.Done():
			rm.logger.Debug("reporting background routine shutting down")
			ticker.Stop()
			return
		case <-ticker.C:
			rm.logger.Debug("reporting background routine tick, writing metrics")
			err := rm.writeMetrics()
			if err != nil {
				rm.logger.Warn("failed to write metrics for reporting store", "error", err)
			}
		}
	}
}

func (rm *ReportingManager) writeMetrics() error {
	agent := rm.currentAgent()
	if agent == nil || !rm.server.IsLeader() {
		return nil
	}
	return rm.writeMetricsWithAgent(agent)
}

func (rm *ReportingManager) writeMetricsWithAgent(agent *c.Agent) error {
	rm.logger.Debug("Writing usage metrics report")

	_, nodeUsage, err := rm.stateProvider.NodeUsage()
	if err != nil {
		return err
	}

	if err := agent.Write(BillableNodes, float64(nodeUsage.Nodes)); err != nil {
		return err
	}

	_, serviceUsage, err := rm.stateProvider.ServiceUsage(nil, false)
	if err != nil {
		return err
	}

	if err := agent.Write(BillableServiceInstances, float64(serviceUsage.BillableServiceInstances)); err != nil {
		return err
	}

	rm.logger.Debug("wrote usage metrics report", "nodes", nodeUsage.Nodes, "service_instances", serviceUsage.BillableServiceInstances)
	return nil
}

// StoreSnapshot writes a census snapshot to the state store
func (rm *ReportingManager) RunManualCensusSnapshot() error {
	rm.logger.Debug("running manual census snapshot")
	if !rm.server.IsLeader() {
		return nil
	}
	if rm.CAgent == nil {
		rm.logger.Debug("skipping census snapshot; reporting agent not initialized")
		return nil
	}

	rm.logger.Debug("generating census snapshot for storage in state store")
	if err := rm.writeMetrics(); err != nil {
		return fmt.Errorf("failed to write metrics prior to snapshot: %w", err)
	}

	snapshot, err := rm.CAgent.Snapshot()
	if err != nil {
		return fmt.Errorf("failed to generate census snapshot: %w", err)
	}

	payload, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("failed to marshal census snapshot: %w", err)
	}

	rm.logger.Debug("storing census snapshot in state store", "snapshot_id", snapshot.ID, "timestamp", snapshot.Timestamp, "version", snapshot.Version)
	req := &structs.CensusRequest{
		Action:  api.CensusPut,
		ID:      snapshot.ID,
		TS:      snapshot.Timestamp.UTC(),
		Version: uint16(snapshot.Version),
		Data:    payload,
	}

	rm.logger.Debug("applying census snapshot request to state store", "request", req)
	if err := rm.server.ApplyCensusRequest(req); err != nil {
		return fmt.Errorf("failed to store census snapshot: %w", err)
	}

	if rm.snapshotRetention > 0 {
		rm.logger.Debug("pruning old census snapshots from state store", "retention", rm.snapshotRetention)
		pruneReq := &structs.CensusRequest{
			Action: api.CensusPrune,
			Cutoff: time.Now().Add(-rm.snapshotRetention).UTC(),
		}
		if err := rm.server.ApplyCensusRequest(pruneReq); err != nil {
			return fmt.Errorf("failed to prune census snapshots: %w", err)
		}
		rm.logger.Debug("pruned old census snapshots from state store")
	}

	rm.logger.Info("stored census snapshot", "snapshot_id", snapshot.ID)
	return nil
}

func (rm *ReportingManager) RunManualSnapshotWriter(ctx context.Context) {
	rm.logger.Debug("starting manual census snapshot routine")
	if rm.manualSnapshotInterval <= 0 {
		rm.logger.Warn("manual snapshot interval not configured, skipping background routine")
		return
	}

	if err := rm.RunManualCensusSnapshot(); err != nil {
		rm.logger.Warn("failed to run manual census snapshot", "error", err)
	}

	ticker := time.NewTicker(rm.manualSnapshotInterval)
	defer ticker.Stop()
	rm.logger.Debug("manual census snapshot routine started", "interval", rm.manualSnapshotInterval)
	for {
		select {
		case <-ctx.Done():
			rm.logger.Debug("manual census snapshot routine shutting down")
			return
		case <-ticker.C:
			rm.logger.Debug("manual census snapshot routine tick, generating and storing census snapshot")
			if err := rm.RunManualCensusSnapshot(); err != nil {
				rm.logger.Warn("failed to run manual census snapshot", "error", err)
			}
		}
	}
}

// Generate Snapshot and Bundles for Census
func (rm *ReportingManager) ListAllSnapshots() (uint64, []csnap.Snapshot, error) {
	rm.logger.Debug("listing all census snapshots from state store")
	snapshots := []csnap.Snapshot{}
	if rm.stateProvider == nil {
		return 0, snapshots, fmt.Errorf("state provider is not initialized")
	}

	index, stateSnapshots, err := rm.stateProvider.CensusListAll()
	if err != nil {
		rm.logger.Error("failed to list census snapshots", "error", err)
		return 0, nil, err
	}

	// If no snapshots exist in the store, create one now
	if len(stateSnapshots) == 0 {
		rm.logger.Info("no census snapshots found in store, creating one now")

		// Write metrics to the reporting store before generating a snapshot to ensure the latest metrics are included
		if err := rm.writeMetrics(); err != nil {
			rm.logger.Error("failed to write metrics for reporting store", "error", err)
			return 0, nil, err
		}
		if rm.CAgent == nil {
			return 0, nil, fmt.Errorf("reporting agent not initialized")
		}

		if snap, err := rm.CAgent.Snapshot(); err != nil {
			rm.logger.Error("failed to generate census snapshot", "error", err)
			return 0, nil, err
		} else {
			rm.logger.Debug("generated first census snapshot", "snapshot_id", snap.ID)
			snapshots = append(snapshots, snap)
		}
		return index, snapshots, nil
	}

	for _, stateSnapshot := range stateSnapshots {
		snapshot, err := getGoCensusSnapshotFromStoreSnapshot(stateSnapshot)
		if err != nil {
			rm.logger.Error("failed to convert store snapshot to go-census snapshot", "error", err)
			return 0, nil, err
		}
		rm.logger.Debug("converted store snapshot to go-census snapshot", "snapshot_id", snapshot.ID)
		snapshots = append(snapshots, *snapshot)
	}

	return index, snapshots, nil
}

func (rm *ReportingManager) GetTodayOnlySnapshot() (*csnap.Snapshot, error) {
	rm.logger.Info("generating today-only census snapshot")

	// Write metrics to the reporting store before generating a snapshot to ensure the latest metrics are included
	if err := rm.writeMetrics(); err != nil {
		rm.logger.Error("failed to write metrics for reporting store", "error", err)
		return nil, err
	}

	snapshot, err := rm.CAgent.Snapshot()
	if err != nil {
		rm.logger.Error("failed to generate census snapshot", "error", err)
		return nil, err
	}

	return &snapshot, nil
}

func (rm *ReportingManager) GetBundle(customerID string, snapshots []csnap.Snapshot) (*clex.Bundle, error) {
	rm.logger.Debug("generating utilization bundle", "customer_id", customerID, "num_snapshots", len(snapshots))
	bundleConfig := clex.BundleConfig{
		CustomerID: customerID,
		Mode:       "manual",
	}
	bundle, err := clex.CreateBundle(snapshots, bundleConfig)
	if err != nil {
		rm.logger.Error("failed to create bundle", "error", err)
		return nil, err
	}

	rm.logger.Debug("generated utilization bundle", "customer_id", customerID, "num_snapshots", len(snapshots))
	return &bundle, nil
}

func (rm *ReportingManager) ResolveCustomerID() (string, error) {
	rm.RLock()
	cached := rm.customerID
	rm.RUnlock()
	if cached != "" {
		rm.logger.Debug("using cached customer id for reporting", "customer_id", cached)
		return cached, nil
	}

	if rm.LicenseManager == nil {
		return "", fmt.Errorf("license manager not initialized")
	}

	lic, err := rm.LicenseManager.License()
	if err != nil {
		rm.logger.Error("failed to retrieve license information", "error", err)
		return "", err
	}
	if lic == nil || lic.CustomerID == "" {
		return "", fmt.Errorf("customer id not available from license")
	}

	rm.logger.Debug("resolved customer id for reporting", "customer_id", lic.CustomerID)
	rm.Lock()
	rm.customerID = lic.CustomerID
	rm.Unlock()
	return lic.CustomerID, nil
}

func (rm *ReportingManager) getManualHTTPClient() *retryablehttp.Client {
	rm.RLock()
	client := rm.manualHTTPClient
	rm.RUnlock()
	if client != nil {
		return client
	}

	rm.Lock()
	defer rm.Unlock()
	if rm.manualHTTPClient != nil {
		return rm.manualHTTPClient
	}
	client = retryablehttp.NewClient()
	client.Logger = rm.logger
	rm.manualHTTPClient = client
	return client
}

func (rm *ReportingManager) SendManualBundle(payload []byte) error {
	if len(payload) == 0 {
		return fmt.Errorf("manual utilization bundle payload is empty")
	}
	client := rm.getManualHTTPClient()
	address := rm.manualServiceAddress
	if address == "" {
		address = clex.DefaultServiceAddress
	}
	req, err := retryablehttp.NewRequest(http.MethodPost, address, payload)
	if err != nil {
		return fmt.Errorf("failed to construct manual utilization request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to transmit manual utilization bundle: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		trimmed := strings.TrimSpace(string(body))
		return fmt.Errorf("manual utilization bundle request failed: status=%d body=%q", resp.StatusCode, trimmed)
	}

	return nil
}

func getGoCensusSnapshotFromStoreSnapshot(storeSnapshot *state.CensusSnapshot) (*csnap.Snapshot, error) {
	if storeSnapshot == nil {
		return nil, fmt.Errorf("cannot generate go-census snapshot from nil store snapshot")
	}

	// Unmarshal the snapshot data into a go-census snapshot
	snapshot := &csnap.Snapshot{}
	err := json.Unmarshal(storeSnapshot.Data, snapshot)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal census snapshot data: %v", err)
	}

	return snapshot, nil
}
