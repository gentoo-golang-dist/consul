// +build consulent

package config

import (
	"fmt"
	"os"
	"reflect"

	"github.com/hashicorp/consul/agent/event"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/go-uuid"
)

func (b *Builder) BuildEnterpriseRuntimeConfig(c *Config) (EnterpriseRuntimeConfig, error) {

	// Auditing
	var auditEnabled *bool
	var auditSinks []event.AuditSink
	if c.Audit != nil {
		// Enabled?
		auditEnabled = c.Audit.Enabled

		// Sinks
		for k, v := range c.Audit.Sinks {
			name := b.stringVal(&k)

			// Match the string "type" to a SinkType
			var t event.SinkType
			switch b.stringVal(v.Type) {
			case "file":
				t = event.FileSink
			default:
				return EnterpriseRuntimeConfig{},
					fmt.Errorf("unknown sink type, type=%v", v.Type)
			}

			// Match the string "format" to a SinkFormat
			var f event.SinkFormat
			switch b.stringVal(v.Format) {
			case "json":
				f = event.JSONSinkFormat
			default:
				return EnterpriseRuntimeConfig{},
					fmt.Errorf("unknown sink format, format=%v", v.Format)
			}

			path := b.stringVal(v.Path)
			deliveryGuarantee := b.stringVal(v.DeliveryGuarantee)
			rotateBytes := b.intVal(v.RotateBytes)
			rotateDuration := b.durationVal("hours", v.RotateDuration)
			rotateMaxFiles := b.intVal(v.RotateMaxFiles)
			auditSinks = append(auditSinks, event.AuditSink{
				Name:              name,
				Type:              t,
				Format:            f,
				Path:              path,
				DeliveryGuarantee: deliveryGuarantee,
				RotateBytes:       rotateBytes,
				RotateDuration:    rotateDuration,
				RotateMaxFiles:    rotateMaxFiles,
			})
		}
	}

	entCfg := EnterpriseRuntimeConfig{
		DNSPreferNamespace:       b.boolVal(c.DNS.PreferNamespace),
		ACLServiceProviderTokens: b.mspTokenVal(c.ACL.Tokens.ManagedServiceProvider),
		ACLMSPDisableBootstrap:   b.boolValWithDefault(c.ACL.MSPDisableBootstrap, false),
		AuditEnabled:             b.boolVal(auditEnabled),
		AuditSinks:               auditSinks,
	}

	// Validate ACLServiceProviderTokens
	for _, token := range entCfg.ACLServiceProviderTokens {
		if _, err := uuid.ParseUUID(token.SecretID); err != nil {
			return EnterpriseRuntimeConfig{},
				fmt.Errorf("acl.tokens.managed_service_provider contains an invalid UUID: %q", token.SecretID)
		}
	}

	// Validate that AuditEnabled can only be true if ACLs are enabled
	aclEnabled := b.boolVal(c.ACL.Enabled)
	if entCfg.AuditEnabled == true && !aclEnabled {
		return EnterpriseRuntimeConfig{},
			fmt.Errorf("audit.enabled cannot be true if ACLs are disabled, audit.enabled=%v acl.enabled=%v", entCfg.AuditEnabled, aclEnabled)
	}

	err := validateAuditSinks(entCfg.AuditSinks)
	if err != nil {
		return EnterpriseRuntimeConfig{}, err
	}

	return entCfg, nil
}

func (b *Builder) mspTokenVal(tokens []ServiceProviderToken) []structs.ServiceProviderToken {
	if tokens == nil {
		return []structs.ServiceProviderToken{}
	}

	out := make([]structs.ServiceProviderToken, len(tokens))
	for i, t := range tokens {
		out[i] = structs.ServiceProviderToken{
			AccessorID: b.stringVal(t.AccessorID),
			SecretID:   b.stringVal(t.SecretID),
		}
	}
	return out
}

// validateEnterpriseConfig is a function to validate the enterprise specific
// configuration items after Parsing but before merging into the overall
// configuration. The original intent is to use it to ensure that we warn
// for enterprise configurations used in OSS.
func (b *Builder) validateEnterpriseConfigKeys(_ *Config, _ []string) error {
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
