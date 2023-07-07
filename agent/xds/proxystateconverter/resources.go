// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package proxystateconverter

import (
	"fmt"

	"github.com/hashicorp/consul/agent/xds/configfetcher"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
	"github.com/hashicorp/go-hclog"

	"github.com/hashicorp/consul/agent/proxycfg"
	pbproxystate "github.com/hashicorp/consul/proto-public/pbproxystate/v1alpha1"
)

// ResourceGenerator is associated with a single gRPC stream and creates xDS
// resources for a single client.
type ResourceGenerator struct {
	Logger         hclog.Logger
	CfgFetcher     configfetcher.ConfigFetcher
	IncrementalXDS bool

	ProxyFeatures  xdscommon.SupportedProxyFeatures
	fullProxyState *pbproxystate.FullProxyState
}

func NewResourceGenerator(
	logger hclog.Logger,
	cfgFetcher configfetcher.ConfigFetcher,
	incrementalXDS bool,
) *ResourceGenerator {
	return &ResourceGenerator{
		Logger:         logger,
		CfgFetcher:     cfgFetcher,
		IncrementalXDS: incrementalXDS,
	}
}

func (g *ResourceGenerator) ProxyStateFromSnapshot(cfgSnap *proxycfg.ConfigSnapshot) (*pbproxystate.FullProxyState, error) {
	err := g.resourcesFromSnapshot(cfgSnap)
	if err != nil {
		return nil, fmt.Errorf("failed to generate FullProxyState: %v", err)
	}

	return g.fullProxyState, nil
}

func (g *ResourceGenerator) resourcesFromSnapshot(cfgSnap *proxycfg.ConfigSnapshot) error {
	g.fullProxyState = &pbproxystate.FullProxyState{
		ProxyState: &pbproxystate.ProxyState{
			Listeners: make([]*pbproxystate.Listener, 0),
			Clusters:  make(map[string]*pbproxystate.Cluster),
			Routes:    make(map[string]*pbproxystate.Route),
			Endpoints: make(map[string]*pbproxystate.Endpoints),
		},
	}
	err := g.listenersFromSnapshot(cfgSnap)
	if err != nil {
		return err
	}
	//g.routesFromSnapshot(cfgSnap)
	//g.clustersFromSnapshot(cfgSnap)
	//g.endpointsFromSnapshot(cfgSnap)
	//g.secretsFromSnapshot(cfgSnap)
}
