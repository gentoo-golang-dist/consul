package agent

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pascaldekloe/goe/verify"
)

func TestDecodeConfig_Segments(t *testing.T) {
	tests := []struct {
		desc             string
		in               string
		c                *Config
		err              error
		parseTemplateErr error
	}{
		{
			in: `{"segment":"thing"}`,
			c:  &Config{Segment: "thing"},
		},
		{
			in: `{"segments":[{"name": "alpha", "bind": "127.0.0.1", "port": 1234, "rpc_listener": true, "advertise": "1.1.1.1"}]}`,
			c: &Config{Segments: []NetworkSegment{{
				Name:        "alpha",
				Bind:        "127.0.0.1",
				Port:        1234,
				RPCListener: true,
				Advertise:   "1.1.1.1",
			}}},
		},
	}

	for _, tt := range tests {
		desc := tt.desc
		if desc == "" {
			desc = tt.in
		}
		t.Run(desc, func(t *testing.T) {
			c, err := DecodeConfig(strings.NewReader(tt.in))
			if got, want := err, tt.err; !reflect.DeepEqual(got, want) {
				t.Fatalf("got error %v want %v", got, want)
			}
			err = c.ResolveTmplAddrs()
			if got, want := err, tt.parseTemplateErr; !reflect.DeepEqual(got, want) {
				t.Fatalf("got error %v on ResolveTmplAddrs, expected %v", err, want)
			}
			got, want := c, tt.c
			verify.Values(t, "", got, want)
		})
	}
}

func TestDecodeConfig_ValidateSegments(t *testing.T) {
	t.Parallel()
	tooManySegments := &Config{Server: true}
	for i := 0; i < SegmentLimit+1; i++ {
		tooManySegments.Segments = append(tooManySegments.Segments, NetworkSegment{})
	}
	if err := ValidateSegments(tooManySegments); !strings.Contains(err.Error(), "Cannot exceed network segment limit") {
		t.Fatalf("bad: %v", err)
	}

	if err := ValidateSegments(&Config{
		Segments: []NetworkSegment{{Name: ""}},
		Server:   true,
	}); !strings.Contains(err.Error(), "Segment name cannot be blank") {
		t.Fatalf("bad: %v", err)
	}

	segmentNameTooLong := &Config{
		Segments: []NetworkSegment{{Name: strings.Repeat("a", SegmentNameLimit+1)}},
		Server:   true,
	}
	if err := ValidateSegments(segmentNameTooLong); !strings.Contains(err.Error(), "exceeds maximum length") {
		t.Fatalf("bad: %v", err)
	}

	duplicatePorts := &Config{
		Segments: []NetworkSegment{
			{Name: "asdf", Port: 1234},
			{Name: "qwer", Port: 1234},
		},
		Server: true,
	}
	if err := ValidateSegments(duplicatePorts); !strings.Contains(err.Error(), "port 1234 overlaps with segment \"asdf\"") {
		t.Fatalf("bad: %v", err)
	}

	duplicateNames := &Config{
		Segments: []NetworkSegment{
			{Name: "asdf", Port: 1234},
			{Name: "asdf", Port: 2345},
		},
		Server: true,
	}
	if err := ValidateSegments(duplicateNames); !strings.Contains(err.Error(), "name \"asdf\" given multiple times") {
		t.Fatalf("bad: %v", err)
	}
}
