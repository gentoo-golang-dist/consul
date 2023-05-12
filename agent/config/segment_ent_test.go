//go:build consulent
// +build consulent

package config

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/consul/sdk/testutil"
)

func TestSegments(t *testing.T) {
	dataDir := testutil.TempDir(t, "consul")
	defer os.RemoveAll(dataDir)

	longName := strings.Repeat("a", 256)

	tests := []testCase{
		{
			desc: "segments.name empty",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json:        []string{`{ "segments":[{ "name":"", "port": 123 }] }`},
			hcl:         []string{`segments = [{ name = "" port = 123 }]`},
			expectedErr: `segment name cannot be empty`,
		},
		{
			desc: "segments.name too long",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json:        []string{fmt.Sprintf(`{ "segments":[{ "name":"%s", "port": 123 }] }`, longName)},
			hcl:         []string{fmt.Sprintf(`segments = [{ name = "%s" port = 123 }]`, longName)},
			expectedErr: `name is too long`,
		},
		{
			desc: "segments.name duplicate",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json:        []string{`{ "segments":[{ "name":"dup", "port": 123 }, { "name":"dup", "port": 456 }] }`},
			hcl:         []string{`segments = [{ name = "dup" port = 123 }, { name = "dup" port = 456 }]`},
			expectedErr: `name is already in use`,
		},
		{
			desc: "segments.max limit exceeded",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json:        []string{`{ "segment_limit": 257 }`},
			hcl:         []string{`segment_limit = 257`},
			expectedErr: `cannot configure more than 256 segments`,
		},
		{
			desc: "segments.port duplicate",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json:        []string{`{ "segments":[{ "name":"a", "port":123 }, { "name":"b", "port": 123 }] }`},
			hcl:         []string{`segments = [{ name = "a" port = 123 }, { name = "b" port = 123 }]`},
			expectedErr: `segments "a" and "b" cannot use the same port (123)`,
		},
		{
			desc: "segments.port conflict with default segment port",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
				`-serf-lan-port=8305`,
			},
			json:        []string{`{ "segments":[{ "name":"a", "port":8305 }] }`},
			hcl:         []string{`segments = [{ name = "a" port = 8305 }]`},
			expectedErr: `segment "a" cannot use the <default> segment's port (ports.serf_lan = 8305)`,
		},
		{
			desc: "segments.port conflict with wan port",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
				`-serf-wan-port=8305`,
			},
			json:        []string{`{ "segments":[{ "name":"a", "port":8305 }] }`},
			hcl:         []string{`segments = [{ name = "a" port = 8305 }]`},
			expectedErr: `segment "a" cannot use the WAN port (ports.serf_wan = 8305)`,
		},
		{
			desc: "segments.advertise any",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json:        []string{`{ "segments":[{ "name":"x", "advertise": "::", "port": 123 }] }`},
			hcl:         []string{`segments = [{ name = "x" advertise = "::" port = 123 }]`},
			expectedErr: `segments[x].advertise cannot be 0.0.0.0, :: or [::]`,
		},
		{
			desc: "segments.advertise socket",
			args: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json:        []string{`{ "segments":[{ "name":"x", "advertise": "unix:///foo", "port": 123 }] }`},
			hcl:         []string{`segments = [{ name = "x" advertise = "unix:///foo" port = 123 }]`},
			expectedErr: `segments[x].advertise cannot be a unix socket`,
		},
		{
			desc: "segment name only on agents",
			args: []string{
				`-data-dir=` + dataDir,
			},
			json:        []string{`{ "server": true, "segment": "a" }`},
			hcl:         []string{` server = true segment = "a" `},
			expectedErr: "segment name can only be set on client agents (server = false)",
		},
		{
			desc: "segments only on servers",
			args: []string{
				`-data-dir=` + dataDir,
			},
			json: []string{`{ "segments":[{ "name":"a", "port": 123 }], "server": false }`},
			hcl: []string{`
                                server = false
                                segments = [ { name = "a" port = 123 } ]`},
			expectedErr: "segments can only be configured on server agents (server = true)",
		},
	}

	for _, tc := range tests {
		for _, format := range []string{"json", "hcl"} {
			name := fmt.Sprintf("%v_%v", tc.desc, format)
			t.Run(name, tc.run(format, dataDir))
		}
	}
}
