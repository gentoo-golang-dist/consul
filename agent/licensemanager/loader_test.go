//go:build consulent
// +build consulent

package licensemanager

import (
	"io/ioutil"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"gotest.tools/v3/env"
)

func TestLoadLicense(t *testing.T) {
	d := t.TempDir()
	lic1 := filepath.Join(d, "one.lic")
	lic2 := filepath.Join(d, "two.lic")
	licLinebreaks := filepath.Join(d, "linebreaks.lic")

	require.NoError(t, ioutil.WriteFile(lic1, []byte("one"), 0600))
	require.NoError(t, ioutil.WriteFile(lic2, []byte("two"), 0600))
	require.NoError(t, ioutil.WriteFile(licLinebreaks, []byte("one\ntwo\r\nthree\r\n\r\n"), 0600))

	type testCase struct {
		blobVar    string
		pathVar    string
		pathConfig string
		err        string
		expected   string
	}

	cases := map[string]testCase{
		"env-var-precedence": {
			blobVar:    "env",
			pathVar:    "/not/found",
			pathConfig: "/not/found",
			expected:   "env",
		},
		"env-path-precedence": {
			pathVar:    lic1,
			pathConfig: "/not/found",
			expected:   "one",
		},
		"use-config": {
			pathConfig: lic2,
			expected:   "two",
		},
		"read-error": {
			pathConfig: "/not/found",
			err:        "error reading from license file \"/not/found\": open /not/found: no such file or directory",
		},
		"read-with-linebreaks": {
			pathConfig: licLinebreaks,
			expected:   "onetwothree",
		},
		"no-license": {},
	}

	for name, tcase := range cases {
		t.Run(name, func(t *testing.T) {
			env.Patch(t, LicenseEnvVar, tcase.blobVar)
			env.Patch(t, LicensePathEnvVar, tcase.pathVar)

			l, err := LoadLicense(tcase.pathConfig)
			if tcase.err != "" {
				require.Error(t, err)
				require.Empty(t, l)
				require.Contains(t, err.Error(), tcase.err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tcase.expected, l)
			}
		})
	}
}
