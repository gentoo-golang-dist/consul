// +build consulent

package checks

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/api"
	"github.com/hashicorp/consul/sdk/testutil/retry"
	//"github.com/stretchr/testify/require"
)

func entServiceID(service string) structs.ServiceID {
	return structs.NewServiceID(service, &structs.EnterpriseMeta{Namespace: "ns1"})
}

// Test that we do a backoff on error.
func TestCheckAlias_remoteErrBackoff_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:      "remote",
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	rpc.AddReply("Health.NodeChecks", fmt.Errorf("failure"))

	chk.Start()
	defer chk.Stop()

	time.Sleep(100 * time.Millisecond)
	if got, want := atomic.LoadUint32(&rpc.Calls), uint32(6); got > want {
		t.Fatalf("got %d updates want at most %d", got, want)
	}

	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthCritical; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// No remote health checks should result in passing on the check.
func TestCheckAlias_remoteNoChecks_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:      "remote",
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{})

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthPassing; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// If the node is critical then the check is critical
func TestCheckAlias_remoteNodeFailure_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:      "remote",
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{
		HealthChecks: []*structs.HealthCheck{
			// Should ignore non-matching node
			&structs.HealthCheck{
				Node:           "A",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Node failure
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Match
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "web",
				Status:         api.HealthPassing,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	})

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthCritical; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// Only passing should result in passing
func TestCheckAlias_remotePassing_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:      "remote",
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{
		HealthChecks: []*structs.HealthCheck{
			// Should ignore non-matching node
			&structs.HealthCheck{
				Node:           "A",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Should ignore non-matching service
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "db",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Match
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "web",
				Status:         api.HealthPassing,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	})

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthPassing; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// Remote service has no healtchecks, but service exists on remote host
func TestCheckAlias_remotePassingWithoutChecksButWithService_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:      "remote",
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{
		HealthChecks: []*structs.HealthCheck{
			// Should ignore non-matching node
			&structs.HealthCheck{
				Node:           "A",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Should ignore non-matching service
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "db",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	})

	injected := structs.IndexedNodeServices{
		NodeServices: &structs.NodeServices{
			Node: &structs.Node{
				Node: "remote",
			},
			Services: make(map[string]*structs.NodeService),
		},
		QueryMeta: structs.QueryMeta{},
	}
	injected.NodeServices.Services["web"] = &structs.NodeService{
		Service:        "web",
		ID:             "web",
		EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
	}
	rpc.AddReply("Catalog.NodeServices", injected)

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthPassing; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// Remote service has no healtchecks, service does not exists on remote host
func TestCheckAlias_remotePassingWithoutChecksAndWithoutService_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:      "remote",
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{
		HealthChecks: []*structs.HealthCheck{
			// Should ignore non-matching node
			&structs.HealthCheck{
				Node:           "A",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Should ignore non-matching service
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "db",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	})

	injected := structs.IndexedNodeServices{
		NodeServices: &structs.NodeServices{
			Node: &structs.Node{
				Node: "remote",
			},
			Services: make(map[string]*structs.NodeService),
		},
		QueryMeta: structs.QueryMeta{},
	}
	rpc.AddReply("Catalog.NodeServices", injected)

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthCritical; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// If any checks are critical, it should be critical
func TestCheckAlias_remoteCritical_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:      "remote",
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{
		HealthChecks: []*structs.HealthCheck{
			// Should ignore non-matching node
			&structs.HealthCheck{
				Node:           "A",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Should ignore non-matching service
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "db",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Match
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "web",
				Status:         api.HealthPassing,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	})

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthCritical; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// If no checks are critical and at least one is warning, then it should warn
func TestCheckAlias_remoteWarning_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:      "remote",
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{
		HealthChecks: []*structs.HealthCheck{
			// Should ignore non-matching node
			&structs.HealthCheck{
				Node:           "A",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Should ignore non-matching service
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "db",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Match
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "web",
				Status:         api.HealthPassing,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "web",
				Status:         api.HealthWarning,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},
		},
	})

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthWarning; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// Only passing should result in passing for node-only checks
func TestCheckAlias_remoteNodeOnlyPassing_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:    "remote",
		CheckID: chkID,
		Notify:  notify,
		RPC:     rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{
		HealthChecks: []*structs.HealthCheck{
			// Should ignore non-matching node
			&structs.HealthCheck{
				Node:           "A",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Should ignore any services
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "db",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Match
			&structs.HealthCheck{
				Node:   "remote",
				Status: api.HealthPassing,
			},
		},
	})

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthPassing; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// Only critical should result in passing for node-only checks
func TestCheckAlias_remoteNodeOnlyCritical_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		Node:    "remote",
		CheckID: chkID,
		Notify:  notify,
		RPC:     rpc,
	}

	rpc.AddReply("Health.NodeChecks", structs.IndexedHealthChecks{
		HealthChecks: []*structs.HealthCheck{
			// Should ignore non-matching node
			&structs.HealthCheck{
				Node:           "A",
				ServiceID:      "web",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Should ignore any services
			&structs.HealthCheck{
				Node:           "remote",
				ServiceID:      "db",
				Status:         api.HealthCritical,
				EnterpriseMeta: structs.EnterpriseMeta{Namespace: "ns1"},
			},

			// Match
			&structs.HealthCheck{
				Node:   "remote",
				Status: api.HealthCritical,
			},
		},
	})

	chk.Start()
	defer chk.Stop()
	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthCritical; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// Test that local checks immediately reflect the subject states when added and
// don't require an update to the subject before being accurate.
func TestCheckAlias_localInitialStatus_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	// We fake a local service web to ensure check if passing works
	notify.Notify.AddServiceID(entServiceID("web"))
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	chk.Start()
	defer chk.Stop()

	// Don't touch the aliased service or it's checks (there are none but this is
	// valid and should be consisded "passing").

	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthPassing; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}

// Local check on non-existing service
func TestCheckAlias_localInitialStatusShouldFailBecauseNoService_Enterprise(t *testing.T) {
	t.Parallel()

	notify := newMockAliasNotify()
	chkID := entCheckID("foo")
	rpc := &mockRPC{}
	chk := &CheckAlias{
		ServiceID: entServiceID("web"),
		CheckID:   chkID,
		Notify:    notify,
		RPC:       rpc,
	}

	chk.Start()
	defer chk.Stop()

	retry.Run(t, func(r *retry.R) {
		if got, want := notify.State(chkID), api.HealthCritical; got != want {
			r.Fatalf("got state %q want %q", got, want)
		}
	})
}
