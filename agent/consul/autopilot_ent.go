//go:build consulent
// +build consulent

package consul

import (
	"fmt"

	"github.com/hashicorp/consul-licensing/license"
	"github.com/hashicorp/consul/agent/metadata"
	autopilot "github.com/hashicorp/raft-autopilot"
	autopilotent "github.com/hashicorp/raft-autopilot-enterprise"
)

type AutopilotEntDelegate struct {
	srv *Server
}

func (p *AutopilotEntDelegate) LicenseCheck(feature autopilotent.LicensedFeature, allowPrevious bool, emitLog bool) error {
	var consulFeature license.Features
	switch feature {
	case autopilotent.FeatureRedundancyZones:
		consulFeature = license.FeatureRedundancyZone
	case autopilotent.FeatureReadReplicas:
		consulFeature = license.FeatureReadScalability
	case autopilotent.FeatureAutoUpgrades:
		consulFeature = license.FeatureAutoUpgrades
	default:
		return fmt.Errorf("the autopilot feature %s is unknown", feature)
	}

	return p.srv.licenseManager.FeatureCheck(consulFeature, allowPrevious, emitLog)
}

func (s *Server) autopilotPromoter() autopilot.Promoter {
	p, err := autopilotent.NewPromoter(&AutopilotEntDelegate{srv: s}, autopilotent.WithLogger(s.logger))

	if err != nil {
		s.logger.Error("Failed to create the enterprise autopilot promoter", "error", err)
		return autopilot.DefaultPromoter()
	}

	return p
}

func (s *Server) autopilotServerExt(srv *metadata.Server) interface{} {
	// Most of the enterprise specific autopilot features are pulled later
	// when Autopilot calls out to the enterprise promoters GetServerExt function.
	// However because marking a server as a read replica comes through a serf tag
	// instead of in Node metadata in the catalog we have to provide it here and the
	// promoter will not overrite this value.
	//
	// TODO (autopilot) In the future we should think more holistically about how
	// the various autopilot information about a server (zone, upgrade version, read replica)
	// are made known to autopilot. Having some in serf tags and others in node meta doesnt
	// seem great. Personally I would love to see all of it in serf tags and get rid of the
	// autopilot configurations for the zone tag and upgrade version tag as well as making
	// those concepts top level knowledge in the Consul configuration. That is a topic
	// for a future RFC though.
	return &autopilotent.Server{
		ReadReplica: srv.ReadReplica,
		// The redundancy zone and auto-ugprade version will be filled in by the promoter
	}
}
