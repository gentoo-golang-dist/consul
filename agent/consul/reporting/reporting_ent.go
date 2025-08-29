//go:build consulent

package reporting

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/licensemanager"
	consulversion "github.com/hashicorp/consul/version"
	c "github.com/hashicorp/go-census"
	cexporter "github.com/hashicorp/go-census/exporter"
	"github.com/hashicorp/go-hclog"
	clex "github.com/hashicorp/licensingexporter"
)

const (
	OptOutLicenseReportingEnvVar = "OPTOUT_LICENSE_REPORTING"
)

const (
	BillableServiceInstances = "consul.billable.service_instances"
	BillableNodes            = "consul.billable.nodes"
)

type EntDeps struct {
	LicenseManager *licensemanager.LicenseManager
	CAgent         *c.Agent
}

func (rm *ReportingManager) initEnterpriseReporting(entDeps EntDeps) error {
	if entDeps.LicenseManager == nil {
		return fmt.Errorf("Ent deps does not include an initialized license manager")
	}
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
	rm.RLock()
	defer rm.RUnlock()

	if !rm.server.IsLeader() || rm.EntDeps.CAgent != nil {
		return nil
	}

	lic, _ := rm.EntDeps.LicenseManager.License()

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

	rm.EntDeps.CAgent, err = setUpReportingAgent(exporter, processID, rm.logger)
	if err != nil {
		rm.logger.Error("could not instantiate reporting agent", "error", err)
		return err
	}
	rm.logger.Info("reporting agent is started")

	// Write initial metrics to the reporting store and export licensing data
	if err := rm.writeMetrics(); err != nil {
		rm.logger.Error("failed to write metrics for reporting store", "error", err)
		return nil
	}
	rm.logger.Info("exported initial metrics")
	return nil
}

func setUpLicenseExporter(lic *license.License, logger hclog.Logger) (*clex.Exporter, error) {
	exporterCfg := clex.Config{
		License:        *lic.License,
		Product:        "consul",
		ProductVersion: consulversion.GetHumanVersion(),
		Logger:         logger,
		AuditConfig: clex.AuditConfig{
			UseDefaultLogger: true,
		},
	}

	// create the license exporter
	return clex.New(exporterCfg)
}

func setUpReportingAgent(exporter cexporter.Exporter, processID string, logger hclog.Logger) (*c.Agent, error) {
	// create reporting configuration
	reportingCfg := c.Config{
		ProcessIDULID: processID,
		Schema:        license.NewCensusSchema(),
		Exporters: map[string]cexporter.Config{
			"licensing": {
				Schedule: cexporter.Schedule{
					Name:     "daily license reporting export",
					Interval: 24 * time.Hour,
				},
				Exporter: exporter,
				Enabled:  true,
			},
		},
	}

	return c.New(reportingCfg, c.WithLogger(logger))
}

func (rm *ReportingManager) StopReportingAgent() error {
	rm.RLock()
	defer rm.RUnlock()

	if rm.EntDeps.CAgent == nil {
		return nil
	}

	err := rm.EntDeps.CAgent.Shutdown()
	if err != nil {
		rm.logger.Error("failed to shutdown reporting agent", "error", err)
		return err
	}
	rm.EntDeps.CAgent = nil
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

func (rm *ReportingManager) Run(ctx context.Context) {
	rm.logger.Trace("Starting reporting background routine")
	ticker := time.NewTicker(rm.tickerInterval)
	for {
		select {
		case <-ctx.Done():
			rm.logger.Debug("reporting background routine shutting down")
			ticker.Stop()
			return
		case <-ticker.C:
			err := rm.writeMetrics()
			if err != nil {
				rm.logger.Warn("failed to write metrics for reporting store", "error", err)
			}
		}
	}
}

func (rm *ReportingManager) writeMetrics() error {
	if rm.server.IsLeader() && rm.CAgent != nil {
		rm.logger.Trace("Writing reporting usage metrics")

		_, nodeUsage, err := rm.stateProvider.NodeUsage()
		if err != nil {
			return err
		}

		err = rm.CAgent.Write(BillableNodes, float64(nodeUsage.Nodes))
		if err != nil {
			return err
		}

		_, serviceUsage, err := rm.stateProvider.ServiceUsage(nil, false)
		if err != nil {
			return err
		}

		err = rm.CAgent.Write(BillableServiceInstances, float64(serviceUsage.BillableServiceInstances))
		if err != nil {
			return err
		}
	}
	return nil
}
