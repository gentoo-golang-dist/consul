//go:build consulent
// +build consulent

package consul

import (
	"testing"

	"github.com/hashicorp/serf/serf"
	"github.com/stretchr/testify/require"

	"github.com/hashicorp/consul/sdk/testutil"
	"github.com/hashicorp/consul/types"
)

func TestMerge_Enterprise_LAN(t *testing.T) {
	type testcase struct {
		segment   string
		server    bool
		partition string
		members   []*serf.Member
		expect    string
	}

	const thisNodeID = "ee954a2f-80de-4b34-8780-97b942a50a99"

	run := func(t *testing.T, tc testcase) {
		delegate := &lanMergeDelegate{
			dc:        "dc1",
			nodeID:    types.NodeID(thisNodeID),
			nodeName:  "node0",
			segment:   tc.segment,
			server:    tc.server,
			partition: tc.partition,
		}

		err := delegate.NotifyMerge(tc.members)

		if tc.expect == "" {
			require.NoError(t, err)
		} else {
			testutil.RequireErrorContains(t, err, tc.expect)
		}
	}

	cases := map[string]testcase{
		"client in the wrong datacenter": {
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:     "dc2",
					name:   "node1",
					server: false,
					build:  "0.7.5",
				}),
			},
			expect: "wrong datacenter",
		},
		"server in the wrong datacenter": {
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:     "dc2",
					name:   "node1",
					server: true,
					build:  "0.7.5",
				}),
			},
			expect: "wrong datacenter",
		},
		"node ID conflict with delegate's ID": {
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:     "dc1",
					name:   "node1",
					id:     thisNodeID,
					server: true,
					build:  "0.7.5",
				}),
			},
			expect: "with this agent's ID",
		},
		"attempting to merge with a cluster on a different segment": {
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:      "dc1",
					name:    "node1",
					server:  true,
					build:   "0.8.5",
					segment: "alpha",
				}),
			},
			expect: `Server member 'node1' part of wrong segment 'alpha', there must be a bad cross-segment client join happening`,
		},
		"client attempting to merge with a cluster on a different partition using a client": {
			server:    false,
			partition: "",
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:        "dc1",
					name:      "node1",
					server:    false,
					build:     "0.8.5",
					partition: "part1",
				}),
			},
			expect: `Member 'node1' part of wrong partition 'part1'`,
		},
		"client attempting to merge with a cluster on a different partition using a server": {
			server:    true,
			partition: "",
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:        "dc1",
					name:      "node1",
					server:    false,
					build:     "0.8.5",
					partition: "part1",
				}),
			},
			expect: "",
		},
		"server attempting to merge with a cluster on a different partition using a client (super invalid)": {
			server:    false,
			partition: "",
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:        "dc1",
					name:      "node1",
					server:    true,
					build:     "0.8.5",
					partition: "part1",
				}),
			},
			expect: `Server member 'node1' part of wrong partition`,
		},
		"server attempting to merge with a cluster on a different partition using a server (super invalid)": {
			server:    true,
			partition: "",
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:        "dc1",
					name:      "node1",
					server:    true,
					build:     "0.8.5",
					partition: "part1",
				}),
			},
			expect: `Server member 'node1' part of wrong partition`,
		},
		"good cluster of plain servers joining a client": {
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:     "dc1",
					name:   "node1",
					server: true,
					build:  "0.8.5",
				}),
				makeTestNode(t, testMember{
					dc:     "dc1",
					name:   "node2",
					server: true,
					build:  "0.8.5",
				}),
			},
			expect: "",
		},
		"good cluster of plain servers joining a server": {
			server: true,
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:     "dc1",
					name:   "node1",
					server: true,
					build:  "0.8.5",
				}),
				makeTestNode(t, testMember{
					dc:     "dc1",
					name:   "node2",
					server: true,
					build:  "0.8.5",
				}),
			},
			expect: "",
		},
		"good cluster of partitioned clients joining a server": {
			server: true,
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:        "dc1",
					name:      "node1",
					server:    false,
					partition: "part1",
					build:     "0.8.5",
				}),
				makeTestNode(t, testMember{
					dc:        "dc1",
					name:      "node2",
					server:    false,
					partition: "part1",
					build:     "0.8.5",
				}),
			},
			expect: "",
		},
		"good cluster of plain servers joining a partitioned client": {
			partition: "part1",
			members: []*serf.Member{
				makeTestNode(t, testMember{
					dc:     "dc1",
					name:   "node1",
					server: true,
					build:  "0.8.5",
				}),
				makeTestNode(t, testMember{
					dc:     "dc1",
					name:   "node2",
					server: true,
					build:  "0.8.5",
				}),
			},
			expect: "",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			run(t, tc)
		})
	}
}
