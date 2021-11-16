//go:build consulent
// +build consulent

package authmethod

import (
	"context"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/stretchr/testify/require"
	"testing"
)

type fakeValidator struct {
	name    string
	entMeta structs.EnterpriseMeta
}

func newFakeValidator(method *structs.ACLAuthMethod) fakeValidator {
	return fakeValidator{
		name:    method.Name,
		entMeta: method.EnterpriseMeta,
	}
}

func (v fakeValidator) Name() string { return v.name }

func (v fakeValidator) Stop() {}

func (v fakeValidator) ValidateLogin(ctx context.Context, loginToken string) (*Identity, error) {
	return nil, nil
}

func (v fakeValidator) NewIdentity() *Identity {
	return nil
}

func TestEntCache_Partitions(t *testing.T) {
	type testCase struct {
		name        string
		populate    []structs.ACLAuthMethod
		target      structs.ACLAuthMethod
		expectMatch bool
	}

	run := func(t *testing.T, tc testCase) {
		cache := NewCache()

		// Populate the cache with provided auth methods.
		for _, method := range tc.populate {
			cache.PutValidatorIfNewer(&method, newFakeValidator(&method), method.ModifyIndex)
		}

		// Get validator for target method.
		idx, validator, ok := cache.GetValidator(&tc.target)
		if !tc.expectMatch {
			require.False(t, ok)
			require.Equal(t, uint64(0), idx)
			require.Nil(t, validator)
			return
		}

		// If we expect a match, ensure cached validator matches target.
		require.True(t, ok)
		require.Equal(t, idx, tc.target.ModifyIndex)

		got, ok := validator.(fakeValidator)
		require.True(t, ok)

		expect := newFakeValidator(&tc.target)
		require.Equal(t, expect, got)
	}

	cases := []testCase{
		{
			name: "has matching method",
			populate: []structs.ACLAuthMethod{
				{
					Name: "my-method",
					Type: "kubernetes",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					RaftIndex: structs.RaftIndex{ModifyIndex: 1},
				},
			},
			target: structs.ACLAuthMethod{
				Name: "my-method",
				Type: "kubernetes",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				RaftIndex: structs.RaftIndex{ModifyIndex: 1},
			},
			expectMatch: true,
		},
		{
			name: "no match - different partition",
			populate: []structs.ACLAuthMethod{
				{
					Name: "my-method",
					Type: "kubernetes",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					RaftIndex: structs.RaftIndex{ModifyIndex: 1},
				},
			},
			target: structs.ACLAuthMethod{
				Name: "my-method",
				Type: "kubernetes",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "not-default",
					Namespace: "default",
				},
				RaftIndex: structs.RaftIndex{ModifyIndex: 2},
			},
			expectMatch: false,
		},
		{
			name: "no match - different ns",
			populate: []structs.ACLAuthMethod{
				{
					Name: "my-method",
					Type: "kubernetes",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					RaftIndex: structs.RaftIndex{ModifyIndex: 1},
				},
			},
			target: structs.ACLAuthMethod{
				Name: "my-method",
				Type: "kubernetes",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "not-default",
				},
				RaftIndex: structs.RaftIndex{ModifyIndex: 2},
			},
			expectMatch: false,
		},
		{
			name: "no match - different name",
			populate: []structs.ACLAuthMethod{
				{
					Name: "my-method",
					Type: "kubernetes",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					RaftIndex: structs.RaftIndex{ModifyIndex: 1},
				},
			},
			target: structs.ACLAuthMethod{
				Name: "my-other-method",
				Type: "kubernetes",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				RaftIndex: structs.RaftIndex{ModifyIndex: 2},
			},
			expectMatch: false,
		},
		{
			// This case also ensures that multiple calls to PutValidatorIfNewer with the same auth method name
			// do not overwrite each other when their enterprise meta does not match.
			name: "matched one",
			populate: []structs.ACLAuthMethod{
				{
					Name: "my-method",
					Type: "kubernetes",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: "default",
						Namespace: "default",
					},
					RaftIndex: structs.RaftIndex{ModifyIndex: 1},
				},
				{
					Name: "my-method",
					Type: "kubernetes",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: "not-default",
						Namespace: "default",
					},
					RaftIndex: structs.RaftIndex{ModifyIndex: 2},
				},
				{
					Name: "my-method",
					Type: "kubernetes",
					EnterpriseMeta: structs.EnterpriseMeta{
						Partition: "default",
						Namespace: "not-default",
					},
					RaftIndex: structs.RaftIndex{ModifyIndex: 3},
				},
			},
			target: structs.ACLAuthMethod{
				Name: "my-method",
				Type: "kubernetes",
				EnterpriseMeta: structs.EnterpriseMeta{
					Partition: "default",
					Namespace: "default",
				},
				RaftIndex: structs.RaftIndex{ModifyIndex: 1},
			},
			expectMatch: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run(t, c)
		})
	}
}
