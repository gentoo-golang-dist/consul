package license

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/hashicorp/go-licensing"
	"github.com/mitchellh/copystructure"
	"github.com/mitchellh/mapstructure"
	"github.com/mitchellh/reflectwalk"
)

// License contains vault specific extensions to the license
type License struct {
	*licensing.License
	Package   Package  `json:"-"`
	Features  Features `json:"features"`
	Temporary bool     `json:"temporary"`
}

// NewLicense wraps a general license with vault specific features
func NewLicense(license *licensing.License) (*License, error) {
	flags, err := parseFlags(license.Flags)
	if err != nil {
		return nil, err
	}

	return &License{
		License:   license,
		Package:   flags.Package,
		Features:  flags.features(),
		Temporary: flags.Temporary,
	}, nil
}

func (lic *License) ToMap() map[string]string {
	m := make(map[string]string)
	if lic != nil {
		m["id"] = lic.LicenseID
		m["customer"] = lic.CustomerID
		m["install_id"] = lic.InstallationID
		m["issue_time"] = lic.IssueTime.String()
		m["start_time"] = lic.StartTime.String()
		m["expiration_time"] = lic.ExpirationTime.String()
		m["product"] = lic.Product
		if pkg, ok := lic.Flags["package"].(string); ok {
			m["package"] = pkg
		}
		features := ""
		first := true

		for _, f := range lic.Features.List() {
			if !first {
				features += ", "
			} else {
				first = false
			}
			features += f.String()
		}
		m["features"] = features
	}

	return m
}

// Clone creates a copy of the license
func (l *License) Clone() (*License, error) {
	lic, err := copystructure.Copy(l)
	if err != nil {
		return nil, err
	}
	licenseCopy := lic.(*License)
	licenseCopy.Features = l.Features
	return licenseCopy, nil
}

// HasFeature if the license has a feature
func (l *License) HasFeature(feature Features) bool {
	return l.Features.HasFeature(feature)
}

func (l *License) MarshalJSON() ([]byte, error) {
	type typeCopy License
	copy := typeCopy(*l)

	// If we have flags, then we want to run it through our flagsWalker
	// wich is a reflectwalk implementation that attempts to turn arbitrary
	// interface{} values into JSON-safe equivalents (more or less). This
	// should always work because the flags were originally encoded in JSON
	// within the license blob
	if copy.Flags != nil {
		flagsCopyRaw, err := copystructure.Copy(copy.Flags)
		if err != nil {
			return nil, err
		}
		flagsCopy, ok := flagsCopyRaw.(map[string]interface{})
		if !ok {
			// This should never fail because we KNOW the input type,
			// but we don't ever want to risk the panic
			return nil, fmt.Errorf("internal error: flags copy is not right type")
		}
		if err := reflectwalk.Walk(flagsCopy, &flagsWalker{}); err != nil {
			return nil, err
		}

		copy.Flags = flagsCopy
	}

	return json.Marshal(&copy)
}

type featureFlags struct {
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

type flagsRaw struct {
	Package   string       `json:"package"`
	Features  featureFlags `json:"features"`
	Temporary bool         `json:"temporary"`
}

type flags struct {
	Package   Package
	Add       Features
	Remove    Features
	Temporary bool
}

func parseFlags(flagMap map[string]interface{}) (*flags, error) {
	flagsJSON, err := json.Marshal(flagMap)
	if err != nil {
		return nil, err
	}

	var raw flagsRaw

	if err := json.Unmarshal(flagsJSON, &raw); err != nil {
		return nil, err
	}

	addFeatures := Features(0)
	rmFeatures := Features(0)
	pkg, err := PackageFromString(raw.Package)
	if err != nil {
		return nil, err
	}

	for _, f := range raw.Features.Add {
		feature, err := FeatureFromString(f)
		if err != nil {
			return nil, err
		}
		addFeatures.AddFeature(feature)
	}

	for _, f := range raw.Features.Remove {
		feature, err := FeatureFromString(f)
		if err != nil {
			return nil, err
		}
		rmFeatures.AddFeature(feature)
	}

	return &flags{Package: pkg, Add: addFeatures, Remove: rmFeatures, Temporary: raw.Temporary}, nil
}

func (f *flags) features() Features {
	resolved := f.Package.Features()
	resolved.AddFeature(f.Add)
	resolved.RemoveFeature(f.Remove)
	return resolved
}

var typMapIfaceIface = reflect.TypeOf(map[interface{}]interface{}{})

// flagsWalker implements interfaces for the reflectwalk package
// (github.com/mitchellh/reflectwalk) that can be used to automatically
// make a JSON compatible map safe for JSON usage. This is currently
// targeted at the map[string]interface{}
//
// Most of the implementation here is just keeping track of where we are
// in the reflectwalk process, so that we can replace values. The key logic
// is in Slice() and SliceElem().
//
// In particular we're looking to replace two cases the msgpack codec causes:
//
//   1.) String values get turned into byte slices. JSON will base64-encode
//       this and we don't want that, so we convert them back to strings.
//
//   2.) Nested maps turn into map[interface{}]interface{}. JSON cannot
//       encode this, so we need to turn it back into map[string]interface{}.
//
type flagsWalker struct {
	lastValue    reflect.Value        // lastValue of map, required for replacement
	loc, lastLoc reflectwalk.Location // locations
	cs           []reflect.Value      // container stack
	csKey        []reflect.Value      // container keys (maps) stack
	csData       interface{}          // current container data
	sliceIndex   []int                // slice index stack (one for each slice in cs)
}

func (w *flagsWalker) Enter(loc reflectwalk.Location) error {
	w.lastLoc = w.loc
	w.loc = loc
	return nil
}

func (w *flagsWalker) Exit(loc reflectwalk.Location) error {
	w.loc = reflectwalk.None
	w.lastLoc = reflectwalk.None

	switch loc {
	case reflectwalk.Map:
		w.cs = w.cs[:len(w.cs)-1]
	case reflectwalk.MapValue:
		w.csKey = w.csKey[:len(w.csKey)-1]
	case reflectwalk.Slice:
		// Split any values that need to be split
		w.cs = w.cs[:len(w.cs)-1]
	case reflectwalk.SliceElem:
		w.csKey = w.csKey[:len(w.csKey)-1]
		w.sliceIndex = w.sliceIndex[:len(w.sliceIndex)-1]
	}

	return nil
}

func (w *flagsWalker) Map(m reflect.Value) error {
	w.cs = append(w.cs, m)
	return nil
}

func (w *flagsWalker) MapElem(m, k, v reflect.Value) error {
	w.csData = k
	w.csKey = append(w.csKey, k)

	w.lastValue = v
	return nil
}

func (w *flagsWalker) Slice(v reflect.Value) error {
	// If we find a []byte slice, it is an HCL-string converted to []byte.
	// Convert it back to a Go string and replace the value so that JSON
	// doesn't base64-encode it.
	if v.Type() == reflect.TypeOf([]byte{}) {
		resultVal := reflect.ValueOf(string(v.Interface().([]byte)))
		switch w.lastLoc {
		case reflectwalk.MapKey:
			m := w.cs[len(w.cs)-1]

			// Delete the old value
			var zero reflect.Value
			m.SetMapIndex(w.csData.(reflect.Value), zero)

			// Set the new key with the existing value
			m.SetMapIndex(resultVal, w.lastValue)

			// Set the key to be the new key
			w.csData = resultVal
		case reflectwalk.MapValue:
			// If we're in a map, then the only way to set a map value is
			// to set it directly.
			m := w.cs[len(w.cs)-1]
			mk := w.csData.(reflect.Value)
			m.SetMapIndex(mk, resultVal)
		case reflectwalk.Slice:
			s := w.cs[len(w.cs)-1]
			s.Index(w.sliceIndex[len(w.sliceIndex)-1]).Set(resultVal)
		default:
			return fmt.Errorf("cannot convert []byte")
		}
	}

	w.cs = append(w.cs, v)
	return nil
}

func (w *flagsWalker) SliceElem(i int, elem reflect.Value) error {
	w.csKey = append(w.csKey, reflect.ValueOf(i))
	w.sliceIndex = append(w.sliceIndex, i)

	// We're looking specifically for map[interface{}]interface{}, but the
	// values in a slice are wrapped up in interface{} so we need to unwrap
	// that first. Therefore, we do three checks: 1.) is it valid? so we
	// don't panic, 2.) is it an interface{}? so we can unwrap it and 3.)
	// after unwrapping the interface do we have the map we expect?
	if !elem.IsValid() {
		return nil
	}

	if elem.Kind() != reflect.Interface {
		return nil
	}

	if inner := elem.Elem(); inner.Type() == typMapIfaceIface {
		// map[interface{}]interface{}, attempt to weakly decode into string keys
		var target map[string]interface{}
		if err := mapstructure.WeakDecode(inner.Interface(), &target); err != nil {
			return err
		}

		elem.Set(reflect.ValueOf(target))
	}

	return nil
}
