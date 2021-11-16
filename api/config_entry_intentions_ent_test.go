//go:build consulent
// +build consulent

package api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAPI_ConfigEntries_ServiceIntentions_Enterprise(t *testing.T) {
	t.Parallel()
	c, s := makeClient(t)
	defer s.Stop()

	ns := c.Namespaces()
	part := c.Partitions()
	if _, _, err := part.Create(context.TODO(), &AdminPartition{Name: "part1"}, nil); err != nil {
		t.Fatalf("err: %v", err)
	}
	if _, _, err := ns.Create(&Namespace{Name: "ns1"}, &WriteOptions{Partition: "part1"}); err != nil {
		t.Fatalf("err: %v", err)
	}

	s.WaitForServiceIntentions(t)

	config_entries := c.ConfigEntries()

	// Allow L7 for all services.
	_, _, err := config_entries.Set(&ProxyConfigEntry{
		Kind: ProxyDefaults,
		Name: ProxyConfigGlobal,
		Config: map[string]interface{}{
			"protocol": "http",
		},
	}, nil)
	require.NoError(t, err)

	entries := []*ServiceIntentionsConfigEntry{
		{
			Kind: ServiceIntentions,
			Name: "foo",
			Sources: []*SourceIntention{
				{
					Name:   "one",
					Action: IntentionActionAllow,
				},
				{
					Name:   "two",
					Action: IntentionActionDeny,
				},
			},
			Partition: "part1",
			Namespace: "ns1",
		},
		{
			Kind: ServiceIntentions,
			Name: "bar",
			Sources: []*SourceIntention{
				{
					Name:   "three",
					Action: IntentionActionAllow,
				},
			},
			// default
		},
	}

	// set them
	for _, entry := range entries {
		_, wm, err := config_entries.Set(entry, nil)
		require.NoError(t, err)
		require.NotNil(t, wm)
		require.NotEqual(t, 0, wm.RequestTime)
	}

	// foo doesn't exist in default/default
	_, _, err = config_entries.Get(ServiceIntentions, "foo", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found")

	// foo doesn't exist in default/ns1
	_, _, err = config_entries.Get(ServiceIntentions, "foo", &QueryOptions{Namespace: "ns1"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found")

	// foo exists in part1/ns1
	entry, qm, err := config_entries.Get(ServiceIntentions, "foo", &QueryOptions{Partition: "part1", Namespace: "ns1"})
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)

	// verify it
	readIxn, ok := entry.(*ServiceIntentionsConfigEntry)
	require.True(t, ok)
	expected := &ServiceIntentionsConfigEntry{
		Kind:      ServiceIntentions,
		Name:      "foo",
		Partition: "part1",
		Namespace: "ns1",
		Sources: []*SourceIntention{
			{
				Name:       "one",
				Partition:  "part1",
				Namespace:  "ns1",
				Action:     "allow",
				Precedence: 9,
				Type:       IntentionSourceConsul,
			},
			{
				Name:       "two",
				Partition:  "part1",
				Namespace:  "ns1",
				Action:     "deny",
				Precedence: 9,
				Type:       IntentionSourceConsul,
			},
		},
		Meta:        nil,
		CreateIndex: readIxn.CreateIndex,
		ModifyIndex: readIxn.ModifyIndex,
	}
	require.Equal(t, expected, readIxn)

	// update it
	entries[0].Meta = map[string]string{"a": "b"}

	// CAS fail
	written, _, err := config_entries.CAS(entries[0], 0, nil)
	require.NoError(t, err)
	require.False(t, written)

	// CAS success
	written, wm, err := config_entries.CAS(entries[0], readIxn.ModifyIndex, nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)
	require.True(t, written)

	// update no cas
	entries[0].Meta = map[string]string{"x": "y"}

	_, wm, err = config_entries.Set(entries[0], nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// list default/default
	gotEntries, qm, err := config_entries.List(ServiceIntentions, nil)
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)
	require.Len(t, gotEntries, 1)

	entry = gotEntries[0]
	readIxn, ok = entry.(*ServiceIntentionsConfigEntry)
	require.True(t, ok)
	expected = &ServiceIntentionsConfigEntry{
		Kind:      ServiceIntentions,
		Name:      "bar",
		Partition: "default",
		Namespace: "default",
		Sources: []*SourceIntention{
			{
				Name:       "three",
				Partition:  "default",
				Namespace:  "default",
				Action:     "allow",
				Precedence: 9,
				Type:       IntentionSourceConsul,
			},
		},
		Meta:        nil,
		CreateIndex: readIxn.CreateIndex, // don't assert for index
		ModifyIndex: readIxn.ModifyIndex, // don't assert for index
	}
	require.Equal(t, expected, readIxn)

	// list part1/ns1
	gotEntries, qm, err = config_entries.List(ServiceIntentions, &QueryOptions{Partition: "part1", Namespace: "ns1"})
	require.NoError(t, err)
	require.NotNil(t, qm)
	require.NotEqual(t, 0, qm.RequestTime)
	require.Len(t, gotEntries, 1)

	entry = gotEntries[0]
	readIxn, ok = entry.(*ServiceIntentionsConfigEntry)
	require.True(t, ok)
	expected = &ServiceIntentionsConfigEntry{
		Kind:      ServiceIntentions,
		Name:      "foo",
		Partition: "part1",
		Namespace: "ns1",
		Sources: []*SourceIntention{
			{
				Name:       "one",
				Partition:  "part1",
				Namespace:  "ns1",
				Action:     "allow",
				Precedence: 9,
				Type:       IntentionSourceConsul,
			},
			{
				Name:       "two",
				Partition:  "part1",
				Namespace:  "ns1",
				Action:     "deny",
				Precedence: 9,
				Type:       IntentionSourceConsul,
			},
		},
		Meta:        map[string]string{"x": "y"},
		CreateIndex: readIxn.CreateIndex, // don't assert for index
		ModifyIndex: readIxn.ModifyIndex, // don't assert for index
	}
	require.Equal(t, expected, readIxn)

	// delete foo in default/default
	wm, err = config_entries.Delete(ServiceIntentions, "foo", nil)
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// foo still exists in part1/ns1
	_, qm, err = config_entries.Get(ServiceIntentions, "foo", &QueryOptions{Partition: "part1", Namespace: "ns1"})
	require.NoError(t, err)
	require.NotNil(t, qm)

	// delete foo in part1/ns1
	wm, err = config_entries.Delete(ServiceIntentions, "foo", &WriteOptions{Partition: "part1", Namespace: "ns1"})
	require.NoError(t, err)
	require.NotNil(t, wm)
	require.NotEqual(t, 0, wm.RequestTime)

	// verify deletion
	_, _, err = config_entries.Get(ServiceIntentions, "foo", &QueryOptions{Partition: "part1", Namespace: "ns1"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found")
}
