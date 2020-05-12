// +build consulent

package structs

import (
	"math/rand"
	"reflect"
	"testing"

	"github.com/hashicorp/consul/lib"
	"github.com/mitchellh/copystructure"
	"github.com/stretchr/testify/require"
)

func TestInternalOIDCAuthMethods_Sort(t *testing.T) {
	lib.SeedMathRand()

	type TYPE = InternalOIDCAuthMethod

	NEW := func(name, namespace string) *InternalOIDCAuthMethod {
		return &InternalOIDCAuthMethod{
			Name:           name,
			EnterpriseMeta: EnterpriseMeta{Namespace: namespace},
		}
	}

	cases := map[string][]*TYPE{
		"empty": []*TYPE{},
		"one": []*TYPE{
			NEW("aaa", "foo"),
		},
		"two implicit defaults": []*TYPE{
			NEW("aaa", ""),
			NEW("bbb", ""),
		},
		"two explicit defaults": []*TYPE{
			NEW("aaa", "default"),
			NEW("bbb", "default"),
		},
		"one implicit one explicit default (1)": []*TYPE{
			NEW("aaa", "default"),
			NEW("bbb", ""),
		},
		"one implicit one explicit default (2)": []*TYPE{
			NEW("aaa", ""),
			NEW("bbb", "default"),
		},
		"same name, different leaf namespaces": []*TYPE{
			NEW("aaa", "bar"),
			NEW("aaa", "foo"),
		},
		"same name, different leaf namespaces, default first": []*TYPE{
			NEW("aaa", "default"),
			NEW("aaa", "alpha"),
		},
		"mix": []*TYPE{
			NEW("aaa", "default"),
			NEW("bbb", "default"),
			NEW("bbb", "beta"),
			NEW("aaa", "gamma"),
		},
	}

	for name, methods := range cases {
		methods := methods
		t.Run(name, func(t *testing.T) {
			// Duplicate the results. Assume that the user already sorted the
			// inputs.
			raw, err := copystructure.Copy(methods)
			require.NoError(t, err)
			expect := raw.([]*TYPE)

			if len(methods) > 1 {
				// Shuffle the inputs to generate the unsorted input.
				for {
					rand.Shuffle(len(methods), func(i, j int) {
						methods[i], methods[j] = methods[j], methods[i]
					})
					if !reflect.DeepEqual(methods, expect) {
						break
					}
				}
			}

			InternalOIDCAuthMethods(methods).Sort()

			require.Equal(t, expect, methods)
		})
	}
}
