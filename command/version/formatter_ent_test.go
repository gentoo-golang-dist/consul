// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package version

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFIPSFormat(t *testing.T) {
	buildDate, _ := time.Parse(time.RFC3339, "2022-06-01T13:18:45Z")
	fipsInfo := VersionInfo{
		HumanVersion: "1.98.0",
		Version:      "1.98.0",
		Prerelease:   "",
		FIPS:         "FIPS 140-2 Enabled, crypto module somemodule",
		Revision:     "a8dne83d47a5f875b60e241c5555a9dneiifn95u",
		BuildDate:    buildDate,
		RPC: RPCVersionInfo{
			Default: 2,
			Min:     1,
			Max:     3,
		},
	}

	formatters := map[string]Formatter{
		"pretty": newPrettyFormatter(),
		// the JSON formatter ignores the showMeta
		"json": newJSONFormatter(),
	}

	for fmtName, formatter := range formatters {
		t.Run(fmtName, func(t *testing.T) {
			actual, err := formatter.Format(&fipsInfo)
			require.NoError(t, err)

			gName := fmt.Sprintf("%s_FIPS", fmtName)

			expected := golden(t, gName, actual)
			require.Equal(t, expected, actual)
		})
	}
}
