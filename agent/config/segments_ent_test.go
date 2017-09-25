// +build ent

package config

import (
	"os"
	"testing"

	"github.com/hashicorp/consul/testutil"
)

func TestSegments(t *testing.T) {
	dataDir := testutil.TempDir(t, "consul")
	defer os.RemoveAll(dataDir)

	tests := []configTest{
		{
			desc: "segments.advertise any",
			flags: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json: []string{`{ "segments":[{ "name":"x",
"advertise": "::", "port": 123 }] }`},
			hcl: []string{`segments = [{ name = "x"
advertise = "::" port = 123 }]`},
			err: `segments[x].advertise cannot be 0.0.0.0, :: or [::]`,
		},
		{
			desc: "segments.advertise socket",
			flags: []string{
				`-data-dir=` + dataDir,
				`-server=true`,
			},
			json: []string{`{ "segments":[{ "name":"x",
"advertise": "unix:///foo" }] }`},
			hcl: []string{`segments = [{ name = "x"
advertise = "unix:///foo" }]`},
			err: `segments[x].advertise cannot be a unix socket`,
		},
		{
			desc: "segment name only on agents",
			flags: []string{
				`-data-dir=` + dataDir,
			},
			json: []string{`{ "server": true, "segment": "a" }`},
			hcl:  []string{` server = true segment = "a" `},
			err:  "Segment name can only be set on agents (server = false)",
		},
		{
			desc: "segments only on servers",
			flags: []string{
				`-data-dir=` + dataDir,
			},
			json: []string{`{ "segments":[{ "name":"a",
            "port": 123 }], "server": false }`},
			hcl: []string{`
                                server = false
                                segments = [ { name = "a"
			port = 123 } ]`},
			err: "Segments can only be configured on servers (server = true)",
		},
	}

	testConfig(t, tests, dataDir)
}
