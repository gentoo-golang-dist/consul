//go:build consulent

package config

import (
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"strconv"

	"github.com/hashicorp/go-uuid"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/consul/reporting"
	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/agent/token"
)

func (b *builder) BuildEnterpriseRuntimeConfig(rt *RuntimeConfig, c *Config) error {
	partition := stringVal(c.Partition)

	rt.EnterpriseRuntimeConfig = EnterpriseRuntimeConfig{
		DNSPreferNamespace:     boolVal(c.DNS.PreferNamespace),
		ACLMSPDisableBootstrap: boolValWithDefault(c.ACL.MSPDisableBootstrap, false),
		AuditEnabled:           boolVal(c.Audit.Enabled),
		AuditRPCEnabled:        boolVal(c.Audit.RPCEnabled),
		LicensePath:            stringVal(c.LicensePath),
		LicensePollBaseTime:    b.durationVal("license_poll_base_time", c.LicensePollBaseTime),
		LicensePollMaxTime:     b.durationVal("license_poll_max_time", c.LicensePollMaxTime),
		LicenseUpdateBaseTime:  b.durationVal("license_update_base_time", c.LicenseUpdateBaseTime),
		LicenseUpdateMaxTime:   b.durationVal("licenseupdatel_max_time", c.LicenseUpdateMaxTime),
		Partition:              partition,
	}

	reportingEnvVar := reporting.ParseReportingConfigEnvVar()
	if reportingEnvVar == nil {
		rt.Reporting.License.Enabled = boolValWithDefault(c.Reporting.License.Enabled, true)
	} else {
		rt.Reporting.License.Enabled = boolVal(reportingEnvVar)
	}

	rt.Reporting.SnapshotRetentionTime = b.durationValWithDefault("reporting.snapshot_retention_time", c.Reporting.SnapshotRetentionTime, reporting.DefaultSnapshotRetention)

	rt.ACLResolverSettings.EnterpriseMeta = *structs.NodeEnterpriseMetaInPartition(acl.PartitionOrDefault(partition))

	for k, v := range c.Audit.Sinks {
		// Match the string "type" to a SinkType
		var t event.SinkType
		switch stringVal(v.Type) {
		case "file":
			t = event.FileSink
		default:
			return fmt.Errorf("unknown sink type, type=%v", v.Type)
		}

		// Match the string "format" to a SinkFormat
		var f event.SinkFormat
		switch stringVal(v.Format) {
		case "json":
			f = event.JSONSinkFormat
		default:
			return fmt.Errorf("unknown sink format, format=%v", v.Format)
		}

		var fileMode uint64
		var err error
		auditLogMode := stringVal(v.Mode)
		if auditLogMode != "" {
			fileMode, err = strconv.ParseUint(auditLogMode, 8, 32)
			if err != nil {
				return fmt.Errorf("invalid mode %q specified for audit log: %w", auditLogMode, err)
			}
		}

		rt.AuditSinks = append(rt.AuditSinks, event.AuditSink{
			Name:              stringVal(&k),
			Type:              t,
			Format:            f,
			Path:              stringVal(v.Path),
			DeliveryGuarantee: stringVal(v.DeliveryGuarantee),
			Mode:              fs.FileMode(fileMode),
			RotateBytes:       intVal(v.RotateBytes),
			RotateDuration:    b.durationVal("hours", v.RotateDuration),
			RotateMaxFiles:    intVal(v.RotateMaxFiles),
		})
	}

	rt.ACLTokens.EnterpriseConfig = token.EnterpriseConfig{
		ACLServiceProviderTokens: b.mspTokenVal(c.ACL.Tokens.ManagedServiceProvider),
	}

	return nil
}

func (b *builder) validateEnterpriseConfig(cfg RuntimeConfig) error {
	// Validate ACLServiceProviderTokens
	for _, token := range cfg.ACLTokens.ACLServiceProviderTokens {
		if _, err := uuid.ParseUUID(token.SecretID); err != nil {
			return fmt.Errorf("acl.tokens.managed_service_provider contains an invalid UUID: %q", token.SecretID)
		}
	}

	if cfg.ServerMode && cfg.Partition != "" {
		return fmt.Errorf("cannot set 'partition' config on a server")
	}

	if cfg.Partition != "" && cfg.SegmentName != "" {
		return fmt.Errorf("cannot set 'partition' and 'segment' at the same time")
	}

	// Validate that AuditEnabled can only be true if ACLs are enabled
	if cfg.AuditEnabled && !cfg.ACLsEnabled {
		return fmt.Errorf("audit.enabled cannot be true if ACLs are disabled")
	}

	if cfg.AuditRPCEnabled && !cfg.AuditEnabled {
		return fmt.Errorf("audit.rpc_enabled cannot be true if audits are disabled")
	}

	err := validateAuditSinks(cfg.AuditSinks)
	return err
}

func (b *builder) mspTokenVal(tokens []ServiceProviderToken) []structs.ServiceProviderToken {
	if tokens == nil {
		return []structs.ServiceProviderToken{}
	}

	out := make([]structs.ServiceProviderToken, len(tokens))
	for i, t := range tokens {
		out[i] = structs.ServiceProviderToken{
			AccessorID: stringVal(t.AccessorID),
			SecretID:   stringVal(t.SecretID),
		}
	}
	return out
}

// validateEnterpriseConfig is a function to validate the enterprise specific
// configuration items after Parsing but before merging into the overall
// configuration. The original intent is to use it to ensure that we warn
// for enterprise configurations used in CE.
func validateEnterpriseConfigKeys(_ *Config) []error {
	return nil
}

func isValidPath(path string) bool {
	// Stat won't work on stdout or stderr, but they're valid for the auditor
	// note(kit): maybe stdout should be its own sink rather than semantics on the FileSink?
	if path == "/dev/stdout" || path == "/dev/stderr" {
		return true
	}
	// Stat the file location and interpret the response. This should work on both unix-like and windows systems.
	info, err := os.Stat(path)
	// We need a file name to write to, if it's just a directory we can't.
	// note(kit): should we pick a default filename or some kind of created-at timestamp string if path is a directory?
	if info != nil && info.IsDir() {
		return false
	}
	// If the file doesn't exist, that's ok we'll make it
	if os.IsNotExist(err) {
		return true
	}
	// Any other kind of path error we'll return an error for
	if err != nil {
		return false
	}
	return true
}

func validateAuditSinks(sinks []event.AuditSink) error {
	for _, sink := range sinks {
		if sink.Name == "" {
			return fmt.Errorf("audit.sink.name cannot be empty, audit.sink.name=%q", sink.Name)
		}
		if sink.Type != "file" {
			return fmt.Errorf("audit.sink.type must be file, audit.sink.name=%q audit.sink.type=%q", sink.Name, sink.Type)
		}
		if sink.Format != "json" {
			return fmt.Errorf("audit.sink.format must be json, audit.sink.name=%q audit.sink.format=%q", sink.Name, sink.Format)
		}
		if !isValidPath(sink.Path) {
			return fmt.Errorf("audit.sink.path must point to a valid file path, audit.sink.name=%q audit.sink.path=%q", sink.Name, sink.Path)
		}
		if sink.DeliveryGuarantee != "best-effort" {
			return fmt.Errorf("audit.sink.delivery_guarantee must be best-effort, audit.sink.name=%q audit.sink.delivery_guarantee=%q", sink.Name, sink.DeliveryGuarantee)
		}
		if sink.RotateBytes < 0 {
			return fmt.Errorf("audit.sink.rotate_bytes must be a positive integer, audit.sink.name=%q audit.sink.rotate_bytes=%v", sink.Name, sink.RotateBytes)
		}
		if !isDuration(reflect.TypeOf(sink.RotateDuration)) {
			return fmt.Errorf("audit.sink.rotate_duration must be a valid duration in seconds (s), minutes (m), and/or hours (h). Ex. \"24h1m30s\" or  audit.sink.name=%s audit.sink.rotate_duration=%v", sink.Name, sink.RotateDuration)
		}
		if sink.RotateMaxFiles < 0 {
			return fmt.Errorf("audit.sink.rotate_max_files must be a positive integer, audit.sink.name=%q audit.sink.rotate_max_files=%v", sink.Name, sink.RotateMaxFiles)
		}
	}
	// Validation passed
	return nil
}
