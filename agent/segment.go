// +build ent

package agent

import "fmt"

func ValidateSegments(conf *Config) error {
	if len(conf.Segments) > SegmentLimit {
		return fmt.Errorf("Cannot exceed network segment limit of %d", SegmentLimit)
	}

	takenPorts := make(map[int]string, len(conf.Segments))
	names := make(map[string]struct{}, len(conf.Segments))
	for _, segment := range conf.Segments {
		if segment.Name == "" {
			return fmt.Errorf("Segment name cannot be blank")
		}

		if len(segment.Name) > SegmentNameLimit {
			return fmt.Errorf("Segment name %q exceeds maximum length of %d", segment.Name, SegmentNameLimit)
		}

		if _, ok := names[segment.Name]; ok {
			return fmt.Errorf("Segment name %q given multiple times. Segment names must be unique.", segment.Name)
		}

		if segment.Port <= 0 {
			return fmt.Errorf("Invalid port number %v, must be > 0 ", segment.Port)
		}
		names[segment.Name] = struct{}{}

		previous, ok := takenPorts[segment.Port]
		if ok {
			return fmt.Errorf("Segment %q port %d overlaps with segment %q", segment.Name, segment.Port, previous)
		}
		takenPorts[segment.Port] = segment.Name
	}

	return nil
}
