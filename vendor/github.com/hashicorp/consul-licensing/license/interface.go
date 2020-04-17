package license

import "github.com/hashicorp/go-licensing/flags"

const productName = "consul-enterprise"

// ConsulFlags is an empty struct used to satisfy the ProductFlags
// interface in go-licensing
type ConsulFlags struct{}

// Product returns the name of this product
func (cf *ConsulFlags) Product() string {
	return productName
}

// Parse takes a map of strings to interfaces and returns a Consul-specific
// flags configuration
func (cf *ConsulFlags) Parse(flags map[string]interface{}) (interface{}, error) {
	return parseFlags(flags)
}

func getFlagFeatures(features Features) []flags.Feature {
	featureList := features.List()
	ifaceFeatures := make([]flags.Feature, len(featureList))
	for i, f := range featureList {
		ifaceFeatures[i] = flags.Feature{
			Name: f.String(),
		}
	}
	return ifaceFeatures
}

func getFlagModules() []flags.Module {
	modules := AllModules()
	ifaceModules := make([]flags.Module, 0, len(modules))
	for _, mod := range modules {
		ifaceModules = append(ifaceModules, flags.Module{
			Name:     mod.String(),
			Features: getFlagFeatures(mod.Features()),
		})
	}
	return ifaceModules
}

// DescribeFlags returns a type that describes all available
// options for a Consul-specific flags configuration
func (cf *ConsulFlags) DescribeFlags() flags.FlagsOptions {
	return flags.FlagsOptions{
		Modules:  getFlagModules(),
		Features: getFlagFeatures(allFeatures()),
		Limits:   nil,
	}
}
