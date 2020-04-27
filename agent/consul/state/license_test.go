// +build consulent

package state

import (
	"testing"

	"github.com/hashicorp/consul/agent/structs"

	"github.com/stretchr/testify/require"
)

func TestState_LicenseDelete(t *testing.T) {
	t.Parallel()
	s := testStateStore(t)

	deleted, err := s.LicenseDelete(1)
	require.NoError(t, err)
	require.False(t, deleted)

	require.NoError(t, s.LicenseSet(2, &structs.StoredLicense{
		Valid:  true,
		Signed: "blah",
		RaftIndex: structs.RaftIndex{
			CreateIndex: 2,
			ModifyIndex: 2,
		},
	}))

	idx, lic, err := s.License(nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, idx)
	require.NotNil(t, lic)
	require.True(t, lic.Valid)
	require.Equal(t, "blah", lic.Signed)

	// delete but wrong index
	deleted, err = s.LicenseDelete(1)
	require.NoError(t, err)
	require.False(t, deleted)

	// delete at the correct index
	deleted, err = s.LicenseDelete(2)
	require.NoError(t, err)
	require.True(t, deleted)

	_, lic, err = s.License(nil)
	require.NoError(t, err)
	require.Nil(t, lic)
}
