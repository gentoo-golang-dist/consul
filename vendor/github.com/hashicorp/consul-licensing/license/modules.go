package license

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Module represents a single licensed module
type Module uint

// Modules is an alias for []Module that we can define some methods on
type Modules []Module

const (
	// Represents no modules
	ModuleNone Module = iota

	// ModuleGVRS is the Global Visibility, Routing and Scale module
	ModuleGVRS

	// ModuleGovernanceAndPolicy is the Governance & Policy module
	ModuleGovernanceAndPolicy

	// Should always be last, add modules above
	numOfModules uint = iota
)

// DisplayString returns the string representation of a given module
// suitable for displaying to users. This should not be used for
// serialization purposes
func (m Module) DisplayString() string {
	switch m {
	case ModuleNone:
		return "none"
	case ModuleGVRS:
		return "Global Visibility, Routing and Scale"
	case ModuleGovernanceAndPolicy:
		return "Governance and Policy"
	default:
		return "unknown"
	}
}

// String returns the string representation of a given module
// suitable for serialization purposes.
func (m Module) String() string {
	switch m {
	case ModuleNone:
		return "none"
	case ModuleGVRS:
		return "global-visibility-routing-scale"
	case ModuleGovernanceAndPolicy:
		return "governance-policy"
	default:
		return "unknown"
	}
}

// AllModules returns a list of all known modules
func AllModules() []Module {
	modules := make([]Module, numOfModules)
	for i := uint(0); i < numOfModules; i++ {
		modules[i] = Module(i)
	}
	return modules
}

// ModuleFromString convert the module name string to a Module
func ModuleFromString(mod string) (Module, error) {
	switch strings.ToLower(mod) {
	case "", "none":
		return ModuleNone, nil
	case "global-visibility-routing-scale":
		return ModuleGVRS, nil
	case "governance-policy":
		return ModuleGovernanceAndPolicy, nil
	default:
		return ModuleNone, fmt.Errorf("invalid module: %q", mod)
	}
}

// Features returns all the features for a module
func (m Module) Features() Features {
	switch m {
	case ModuleGVRS:
		return FeatureReadScalability | FeatureNetworkSegments | FeatureAdvancedFederation | FeatureRedundancyZone

	case ModuleGovernanceAndPolicy:
		return FeatureNamespaces | FeatureSSO | FeatureAuditLogging | FeatureAdminPartitions

	default:
		return FeatureNone
	}
}

// Features returns the combined set of features for all modules in the list
func (m Modules) Features() Features {
	features := FeatureNone
	for _, mod := range m {
		features |= mod.Features()
	}
	return features
}

// MarshalJSON will output the Module as a JSON string
func (m *Module) MarshalJSON() ([]byte, error) {
	return json.Marshal(m.String())
}

// UnmarshalJSON will convert the JSON string representation
// of the Module into the numeric form
func (m *Module) UnmarshalJSON(b []byte) error {
	var modStr string
	if err := strictUnmarshal(b, &modStr); err != nil {
		return err
	}

	mod, err := ModuleFromString(modStr)
	if err != nil {
		return err
	}

	*m = mod
	return nil
}
