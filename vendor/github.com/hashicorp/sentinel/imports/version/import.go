// Package version contains a Sentinel plugin for performing version operations.
package version

import (
	"fmt"

	"github.com/hashicorp/go-version"
	sdk "github.com/hashicorp/sentinel-sdk"
	"github.com/hashicorp/sentinel-sdk/framework"
)

// New creates a new Import.
func New() sdk.Import {
	return &framework.Import{
		Root: &root{},
	}
}

type root struct {
	Version *version.Version
}

// framework.Root impl.
func (m *root) Configure(raw map[string]interface{}) error {
	return nil
}

// framework.NamespaceCreator impl.
func (m *root) Namespace() framework.Namespace {
	return &versionNamespace{m.Version}
}

// versionNamespace is the root-level namespace.
type versionNamespace struct {
	Version *version.Version
}

// framework.Namespace impl.
func (r *versionNamespace) Get(key string) (interface{}, error) {
	return nil, nil
}

// framework.New impl.
func (r *versionNamespace) New(data map[string]interface{}) (framework.Namespace, error) {
	if _, ok := data["version"]; !ok {
		return nil, fmt.Errorf("could not find valid semver version")
	}

	s := fmt.Sprintf("%v", data["version"])
	val, err := version.NewVersion(s)
	if err != nil {
		return nil, err
	}
	return &fixedVersion{Version: val}, nil
}

// framework.Call impl.
func (r *versionNamespace) Func(key string) interface{} {
	switch key {
	case "new":
		return func(s string) (interface{}, error) {
			val, err := version.NewVersion(s)
			if err != nil {
				return nil, err
			}

			return &fixedVersion{
				Version: val,
			}, nil
		}
	}
	return nil
}

// Holds a fixed version. Created via the `new` function.
type fixedVersion struct {
	Version *version.Version
}

// framework.Namespace impl.
func (f *fixedVersion) Get(key string) (interface{}, error) {
	switch key {
	case "major":
		return f.Version.Segments64()[0], nil
	case "minor":
		return f.Version.Segments64()[1], nil
	case "patch":
		return f.Version.Segments64()[2], nil
	case "prerelease":
		return f.Version.Prerelease(), nil
	case "metadata":
		return f.Version.Metadata(), nil
	default:
		return nil, fmt.Errorf("unsupported field: %s", key)
	}
}

// framework.Call impl.
func (f *fixedVersion) Func(key string) interface{} {
	switch key {
	case "gt", "greater_than":
		return func(s string) (interface{}, error) {
			val, err := version.NewVersion(s)
			if err != nil {
				return nil, err
			}
			return f.Version.GreaterThan(val), nil
		}
	case "gte", "greater_than_or_equals":
		return func(s string) (interface{}, error) {
			val, err := version.NewVersion(s)
			if err != nil {
				return nil, err
			}
			return f.Version.GreaterThanOrEqual(val), nil
		}
	case "lt", "less_than":
		return func(s string) (interface{}, error) {
			val, err := version.NewVersion(s)
			if err != nil {
				return nil, err
			}
			return f.Version.LessThan(val), nil
		}
	case "lte", "less_than_or_equals":
		return func(s string) (interface{}, error) {
			val, err := version.NewVersion(s)
			if err != nil {
				return nil, err
			}
			return f.Version.LessThanOrEqual(val), nil
		}
	case "eq", "equals":
		return func(s string) (interface{}, error) {
			val, err := version.NewVersion(s)
			if err != nil {
				return nil, err
			}
			return f.Version.Equal(val), nil
		}
	case "cmp", "compare":
		return func(s string) (interface{}, error) {
			val, err := version.NewVersion(s)
			if err != nil {
				return nil, err
			}
			return f.Version.Compare(val), nil
		}
	case "sat", "satisfies":
		return func(s string) (interface{}, error) {
			con, err := version.NewConstraint(s)
			if err != nil {
				return nil, err
			}
			return con.Check(f.Version), nil
		}
	}
	return nil
}

// framework.Map impl.
func (f *fixedVersion) Map() (map[string]interface{}, error) {
	s := f.Version.Segments64()
	m := map[string]interface{}{
		"major":      s[0],
		"minor":      s[1],
		"patch":      s[2],
		"prerelease": f.Version.Prerelease(),
		"metadata":   f.Version.Metadata(),
		"version":    f.Version.String(),
	}
	return m, nil
}
