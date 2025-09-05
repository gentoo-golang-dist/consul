package main

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompareVersionToVersionFile(t *testing.T) {
	type testCase struct {
		name            string
		expectedVersion string
		versionFilePath string
		expectedErr     error
	}

	run := func(t *testing.T, tc testCase) {
		err := compareVersionToVersionFile(tc.expectedVersion, tc.versionFilePath)
		if tc.expectedErr == nil {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, tc.expectedErr.Error())
		}
	}

	testCases := []testCase{
		{
			name:            "1.14.x match",
			versionFilePath: "../testdata/consul_versions/VERSION_1_14",
			expectedVersion: "1.14.x",
		},
		{
			name:            "version mismatch 1.14 - expect error",
			versionFilePath: "../testdata/consul_versions/VERSION_1_15",
			expectedVersion: "1.14.x",
			expectedErr:     errors.New("unmatched version: want [1 14], got [1 15]"),
		},
		{
			name:            "1.15.x match",
			versionFilePath: "../testdata/consul_versions/VERSION_1_15",
			expectedVersion: "1.15.x",
		},
		{
			name:            "1.15 match",
			versionFilePath: "../testdata/consul_versions/VERSION_1_15",
			expectedVersion: "1.15",
		},
		{
			name:            "version mismatch 1.15 - expect error",
			versionFilePath: "../testdata/consul_versions/VERSION_1_14",
			expectedVersion: "1.15.x",
			expectedErr:     errors.New("unmatched version: want [1 15], got [1 14]"),
		},
		{
			name:            "bad versioin file - expect error",
			versionFilePath: "../testdata/consul_versions/VERSION_bad",
			expectedVersion: "1.15.x",
			expectedErr:     errors.New("error parsing version string"),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) { run(t, tc) })
	}
}
