//go:build consulent
// +build consulent

package structs

import "github.com/mitchellh/go-testing-interface"

// TestConnectProxyConfig returns a ConnectProxyConfig representing a valid
// Connect proxy.
func TestConnectProxyConfig_Enterprise(t testing.T) ConnectProxyConfig {
	return ConnectProxyConfig{
		DestinationServiceName: "web",
		Upstreams:              TestUpstreams_Enterprise(t),
	}
}

// TestUpstreams returns a set of upstreams to be used in tests exercising most
// important configuration patterns.
func TestUpstreams_Enterprise(t testing.T) Upstreams {
	return Upstreams{
		{
			// We rely on this one having default type in a few tests...
			DestinationName:      "db",
			DestinationNamespace: "bar",
			DestinationPartition: "default",
			LocalBindPort:        9191,
			Config: map[string]interface{}{
				// Float because this is how it is decoded by JSON decoder so this
				// enables the value returned to be compared directly to a decoded JSON
				// response without spurios type loss.
				"connect_timeout_ms": float64(1000),
			},
		},
	}
}
