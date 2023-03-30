//go:build consulent
// +build consulent

package rate

import (
	"github.com/hashicorp/consul/agent/consul/fsm"
	"github.com/hashicorp/consul/agent/consul/state"
	"github.com/hashicorp/consul/agent/consul/stream"
	"github.com/hashicorp/go-hclog"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestNewRateLimitController(t *testing.T) {
	t.Parallel()

	publisher := stream.NewEventPublisher(1 * time.Millisecond)
	fsm := fsm.NewFromDeps(fsm.Deps{
		Logger: hclog.New(nil),
		NewStateStore: func() *state.Store {
			return state.NewStateStoreWithEventPublisher(nil, publisher)
		},
		Publisher: publisher,
	})

	controller := NewRateLimiterController(fsm, publisher, hclog.Default())
	require.NotNil(t, controller)

}
