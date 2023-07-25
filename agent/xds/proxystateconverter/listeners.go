// Copyright (c) HashiCorp, Inc.
// SPDX-License-Identifier: MPL-2.0

package proxystateconverter

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	envoy_core_v3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	envoy_listener_v3 "github.com/envoyproxy/go-control-plane/envoy/config/listener/v3"
	envoy_extensions_filters_listener_http_inspector_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/listener/http_inspector/v3"
	envoy_tls_inspector_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/listener/tls_inspector/v3"
	envoy_connection_limit_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/connection_limit/v3"
	envoy_http_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	envoy_sni_cluster_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/sni_cluster/v3"
	envoy_tls_v3 "github.com/envoyproxy/go-control-plane/envoy/extensions/transport_sockets/tls/v3"
	"github.com/google/uuid"
	"github.com/hashicorp/consul/agent/xds/config"
	"github.com/hashicorp/consul/agent/xds/constants"
	"github.com/hashicorp/consul/agent/xds/kernelsupport"
	pbmesh "github.com/hashicorp/consul/proto-public/pbmesh/v1alpha1"

	"github.com/hashicorp/go-hclog"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/hashicorp/consul/acl"
	"github.com/hashicorp/consul/agent/connect"
	"github.com/hashicorp/consul/agent/proxycfg"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/envoyextensions/xdscommon"
	"github.com/hashicorp/consul/lib"
	"github.com/hashicorp/consul/sdk/iptables"
	"github.com/hashicorp/consul/types"
)

const virtualIPTag = "virtual"

// listenersFromSnapshot returns the xDS API representation of the "listeners" in the snapshot.
func (s *ResourceGenerator) listenersFromSnapshot(cfgSnap *proxycfg.ConfigSnapshot) error {
	if cfgSnap == nil {
		return errors.New("nil config given")
	}

	switch cfgSnap.Kind {
	case structs.ServiceKindConnectProxy:
		return s.listenersFromSnapshotConnectProxy(cfgSnap)
	case structs.ServiceKindTerminatingGateway,
		structs.ServiceKindMeshGateway,
		structs.ServiceKindIngressGateway,
		structs.ServiceKindAPIGateway:
		// TODO(proxystate): finish gateways
		//return s.listenersFromSnapshotGateway(cfgSnap)
	default:
		return fmt.Errorf("Invalid service kind: %v", cfgSnap.Kind)
	}
	return nil
}

// listenersFromSnapshotConnectProxy returns the "listeners" for a connect proxy service
func (s *ResourceGenerator) listenersFromSnapshotConnectProxy(cfgSnap *proxycfg.ConfigSnapshot) error {
	// This is the list of listeners we add to. It will be empty to start.
	listeners := s.proxyState.Listeners
	var err error

	// Configure inbound listener.
	inboundListener, err := s.makeInboundListener(cfgSnap, xdscommon.PublicListenerName)
	if err != nil {
		return err
	}
	listeners = append(listeners, inboundListener)

	// This outboundListener is exclusively used when transparent proxy mode is active.
	// In that situation there is a single listener where we are redirecting outbound traffic,
	// and each upstream gets a filter chain attached to that listener.
	var outboundListener *pbmesh.Listener

	if cfgSnap.Proxy.Mode == structs.ProxyModeTransparent {
		outboundListener = &pbmesh.Listener{}
		port := iptables.DefaultTProxyOutboundPort
		if cfgSnap.Proxy.TransparentProxy.OutboundListenerPort != 0 {
			port = cfgSnap.Proxy.TransparentProxy.OutboundListenerPort
		}

		outboundListener.Capabilities = append(outboundListener.Capabilities, pbmesh.Capability_CAPABILITY_TRANSPARENT)

		opts := makeListenerOpts{
			name: xdscommon.OutboundListenerName,
			//accessLogs: cfgSnap.Proxy.AccessLogs,
			addr:      "127.0.0.1",
			port:      port,
			direction: pbmesh.Direction_DIRECTION_OUTBOUND,
			logger:    s.Logger,
		}
		outboundListener = makeListener(opts)
	}

	// TODO(proxystate): tracing escape hatch should be added to the top level in proxystate, and used in xds generation.
	//proxyCfg, err := config.ParseProxyConfig(cfgSnap.Proxy.Config)
	//if err != nil {
	//	// Don't hard fail on a config typo, just warn. The parse func returns
	//	// default config if there is an error so it's safe to continue.
	//	s.Logger.Warn("failed to parse Connect.Proxy.Config", "error", err)
	//}
	//var tracing *envoy_http_v3.HttpConnectionManager_Tracing
	//if proxyCfg.ListenerTracingJSON != "" {
	//	if tracing, err = makeTracingFromUserConfig(proxyCfg.ListenerTracingJSON); err != nil {
	//		s.Logger.Warn("failed to parse ListenerTracingJSON config", "error", err)
	//	}
	//}

	upstreamsSnapshot, err := cfgSnap.ToConfigSnapshotUpstreams()
	if err != nil {
		return err
	}

	for uid, chain := range cfgSnap.ConnectProxy.DiscoveryChain {
		upstreamCfg, skip := cfgSnap.ConnectProxy.GetUpstream(uid, &cfgSnap.ProxyID.EnterpriseMeta)
		if skip {
			// Discovery chain is not associated with a known explicit or implicit upstream so it is skipped.
			continue
		}

		cfg := s.getAndModifyUpstreamConfigForListener(uid, upstreamCfg, chain)

		// If escape hatch is present, create a listener from it and move on to the next
		if cfg.EnvoyListenerJSON != "" {
			upstreamListener := &pbmesh.Listener{
				EscapeHatchListener: cfg.EnvoyListenerJSON,
			}
			listeners = append(listeners, upstreamListener)
			continue
		}

		// RDS, Envoy's Route Discovery Service, is only used for HTTP services with a customized discovery chain.
		useRDS := chain.Protocol != "tcp" && !chain.Default

		var clusterName string
		if !useRDS {
			// When not using RDS we must generate a cluster name to attach to the filter chain.
			// With RDS, cluster names get attached to the dynamic routes instead.
			target, err := simpleChainTarget(chain)
			if err != nil {
				return err
			}

			clusterName = s.getTargetClusterName(upstreamsSnapshot, chain, target.ID, false, false)
			if clusterName == "" {
				continue
			}
		}

		filterName := fmt.Sprintf("%s.%s.%s.%s", chain.ServiceName, chain.Namespace, chain.Partition, chain.Datacenter)

		// Generate the upstream listeners for when they are explicitly set with a local bind port or socket path
		if upstreamCfg != nil && upstreamCfg.HasLocalPortOrSocket() {
			router, err := s.makeUpstreamRouter(routerOpts{
				//accessLogs:  &cfgSnap.Proxy.AccessLogs,
				routeName:   uid.EnvoyID(),
				clusterName: clusterName,
				filterName:  filterName,
				protocol:    cfg.Protocol,
				useRDS:      useRDS,
			})
			if err != nil {
				return err
			}

			opts := makeListenerOpts{
				name: uid.EnvoyID(),
				//accessLogs: cfgSnap.Proxy.AccessLogs,
				direction: pbmesh.Direction_DIRECTION_OUTBOUND,
				logger:    s.Logger,
				upstream:  upstreamCfg,
			}
			upstreamListener := makeListener(opts)
			upstreamListener.BalanceConnections = balanceConnections[cfg.BalanceOutboundConnections]

			upstreamListener.Routers = append(upstreamListener.Routers, router)
			listeners = append(listeners, upstreamListener)

			// Avoid creating filter chains below for upstreams that have dedicated listeners
			continue
		}

		// The rest of this loop is used exclusively for transparent proxies.
		// Below we create a filter chain per upstream, rather than a listener per upstream
		// as we do for explicit upstreams above.

		upstreamRouter, err := s.makeUpstreamRouter(routerOpts{
			//accessLogs:  &cfgSnap.Proxy.AccessLogs,
			routeName:   uid.EnvoyID(),
			clusterName: clusterName,
			filterName:  filterName,
			protocol:    cfg.Protocol,
			useRDS:      useRDS,
			//tracing:     tracing,
		})
		if err != nil {
			return err
		}

		endpoints := cfgSnap.ConnectProxy.WatchedUpstreamEndpoints[uid][chain.ID()]
		uniqueAddrs := make(map[string]struct{})

		if chain.Partition == cfgSnap.ProxyID.PartitionOrDefault() {
			for _, ip := range chain.AutoVirtualIPs {
				uniqueAddrs[ip] = struct{}{}
			}
			for _, ip := range chain.ManualVirtualIPs {
				uniqueAddrs[ip] = struct{}{}
			}
		}

		// Match on the virtual IP for the upstream service (identified by the chain's ID).
		// We do not match on all endpoints here since it would lead to load balancing across
		// all instances when any instance address is dialed.
		for _, e := range endpoints {
			if e.Service.Kind == structs.ServiceKind(structs.TerminatingGateway) {
				key := structs.ServiceGatewayVirtualIPTag(chain.CompoundServiceName())

				if vip := e.Service.TaggedAddresses[key]; vip.Address != "" {
					uniqueAddrs[vip.Address] = struct{}{}
				}

				continue
			}
			if vip := e.Service.TaggedAddresses[structs.TaggedAddressVirtualIP]; vip.Address != "" {
				uniqueAddrs[vip.Address] = struct{}{}
			}

			// The virtualIPTag is used by consul-k8s to store the ClusterIP for a service.
			// We only match on this virtual IP if the upstream is in the proxy's partition.
			// This is because the IP is not guaranteed to be unique across k8s clusters.
			if acl.EqualPartitions(e.Node.PartitionOrDefault(), cfgSnap.ProxyID.PartitionOrDefault()) {
				if vip := e.Service.TaggedAddresses[virtualIPTag]; vip.Address != "" {
					uniqueAddrs[vip.Address] = struct{}{}
				}
			}
		}
		if len(uniqueAddrs) > 2 {
			s.Logger.Debug("detected multiple virtual IPs for an upstream, all will be used to match traffic",
				"upstream", uid, "ip_count", len(uniqueAddrs))
		}

		// For every potential address we collected, create the appropriate address prefix to match on.
		// In this case we are matching on exact addresses, so the prefix is the address itself,
		// and the prefix length is based on whether it's IPv4 or IPv6.
		upstreamRouter.Match = makeRouterMatchFromAddrs(uniqueAddrs)

		// Only attach the filter chain if there are addresses to match on
		if upstreamRouter.Match != nil && len(upstreamRouter.Match.PrefixRanges) > 0 {
			outboundListener.Routers = append(outboundListener.Routers, upstreamRouter)
		}
	}
	requiresTLSInspector := false
	requiresHTTPInspector := false

	configuredPorts := make(map[int]interface{})
	err = cfgSnap.ConnectProxy.DestinationsUpstream.ForEachKeyE(func(uid proxycfg.UpstreamID) error {
		svcConfig, ok := cfgSnap.ConnectProxy.DestinationsUpstream.Get(uid)
		if !ok || svcConfig == nil {
			return nil
		}

		if structs.IsProtocolHTTPLike(svcConfig.Protocol) {
			if _, ok := configuredPorts[svcConfig.Destination.Port]; ok {
				return nil
			}
			configuredPorts[svcConfig.Destination.Port] = struct{}{}
			const name = "~http" // name used for the shared route name
			routeName := clusterNameForDestination(cfgSnap, name, fmt.Sprintf("%d", svcConfig.Destination.Port), svcConfig.NamespaceOrDefault(), svcConfig.PartitionOrDefault())
			upstreamRouter, err := s.makeUpstreamRouter(routerOpts{
				//accessLogs: &cfgSnap.Proxy.AccessLogs,
				routeName:  routeName,
				filterName: routeName,
				protocol:   svcConfig.Protocol,
				useRDS:     true,
				//tracing:    tracing,
			})
			if err != nil {
				return err
			}
			upstreamRouter.Match = makeRouterMatchFromAddressWithPort("", svcConfig.Destination.Port)
			outboundListener.Routers = append(outboundListener.Routers, upstreamRouter)
			requiresHTTPInspector = true
		} else {
			for _, address := range svcConfig.Destination.Addresses {
				clusterName := clusterNameForDestination(cfgSnap, uid.Name, address, uid.NamespaceOrDefault(), uid.PartitionOrDefault())

				upstreamRouter, err := s.makeUpstreamRouter(routerOpts{
					//accessLogs:  &cfgSnap.Proxy.AccessLogs,
					routeName:   uid.EnvoyID(),
					clusterName: clusterName,
					filterName:  clusterName,
					protocol:    svcConfig.Protocol,
					//tracing:     tracing,
				})
				if err != nil {
					return err
				}

				upstreamRouter.Match = makeRouterMatchFromAddressWithPort(address, svcConfig.Destination.Port)
				outboundListener.Routers = append(outboundListener.Routers, upstreamRouter)

				requiresTLSInspector = len(upstreamRouter.Match.ServerNames) != 0 || requiresTLSInspector
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	if requiresTLSInspector {
		outboundListener.Capabilities = append(outboundListener.Capabilities, pbmesh.Capability_CAPABILITY_L4_TLS_INSPECTION)
	}

	if requiresHTTPInspector {
		outboundListener.Capabilities = append(outboundListener.Capabilities, pbmesh.Capability_CAPABILITY_L7_PROTOCOL_INSPECTION)
	}

	// Looping over explicit and implicit upstreams is only needed for cross-peer
	// because they do not have discovery chains.
	for _, uid := range cfgSnap.ConnectProxy.PeeredUpstreamIDs() {
		upstreamCfg, skip := cfgSnap.ConnectProxy.GetUpstream(uid, &cfgSnap.ProxyID.EnterpriseMeta)
		if skip {
			// Not associated with a known explicit or implicit upstream so it is skipped.
			continue
		}

		peerMeta, found := cfgSnap.ConnectProxy.UpstreamPeerMeta(uid)
		if !found {
			s.Logger.Warn("failed to fetch upstream peering metadata for listener", "uid", uid)
		}
		cfg := s.getAndModifyUpstreamConfigForPeeredListener(uid, upstreamCfg, peerMeta)

		// If escape hatch is present, create a listener from it and move on to the next
		if cfg.EnvoyListenerJSON != "" {
			upstreamListener := &pbmesh.Listener{
				EscapeHatchListener: cfg.EnvoyListenerJSON,
			}
			listeners = append(listeners, upstreamListener)
			continue
		}

		tbs, ok := cfgSnap.ConnectProxy.UpstreamPeerTrustBundles.Get(uid.Peer)
		if !ok {
			// this should never happen since we loop through upstreams with
			// set trust bundles
			return fmt.Errorf("trust bundle not ready for peer %s", uid.Peer)
		}

		clusterName := generatePeeredClusterName(uid, tbs)

		// Generate the upstream listeners for when they are explicitly set with a local bind port or socket path
		if upstreamCfg != nil && upstreamCfg.HasLocalPortOrSocket() {
			upstreamRouter, err := s.makeUpstreamRouter(routerOpts{
				//accessLogs:  &cfgSnap.Proxy.AccessLogs,
				clusterName: clusterName,
				filterName: fmt.Sprintf("%s.%s.%s",
					upstreamCfg.DestinationName,
					upstreamCfg.DestinationNamespace,
					upstreamCfg.DestinationPeer),
				routeName:  uid.EnvoyID(),
				protocol:   cfg.Protocol,
				useRDS:     false,
				statPrefix: "upstream_peered.",
			})
			if err != nil {
				return err
			}

			opts := makeListenerOpts{
				name: uid.EnvoyID(),
				//accessLogs: cfgSnap.Proxy.AccessLogs,
				direction: pbmesh.Direction_DIRECTION_OUTBOUND,
				logger:    s.Logger,
				upstream:  upstreamCfg,
			}
			upstreamListener := makeListener(opts)
			upstreamListener.BalanceConnections = balanceConnections[cfg.BalanceOutboundConnections]

			upstreamListener.Routers = []*pbmesh.Router{
				upstreamRouter,
			}
			listeners = append(listeners, upstreamListener)

			// Avoid creating filter chains below for upstreams that have dedicated listeners
			continue
		}

		// The rest of this loop is used exclusively for transparent proxies.
		// Below we create a filter chain per upstream, rather than a listener per upstream
		// as we do for explicit upstreams above.

		upstreamRouter, err := s.makeUpstreamRouter(routerOpts{
			//accessLogs:  &cfgSnap.Proxy.AccessLogs,
			routeName:   uid.EnvoyID(),
			clusterName: clusterName,
			filterName: fmt.Sprintf("%s.%s.%s",
				uid.Name,
				uid.NamespaceOrDefault(),
				uid.Peer),
			protocol:   cfg.Protocol,
			useRDS:     false,
			statPrefix: "upstream_peered.",
			//tracing:    tracing,
		})
		if err != nil {
			return err
		}

		endpoints, _ := cfgSnap.ConnectProxy.PeerUpstreamEndpoints.Get(uid)
		uniqueAddrs := make(map[string]struct{})

		// Match on the virtual IP for the upstream service (identified by the chain's ID).
		// We do not match on all endpoints here since it would lead to load balancing across
		// all instances when any instance address is dialed.
		for _, e := range endpoints {
			if vip := e.Service.TaggedAddresses[structs.TaggedAddressVirtualIP]; vip.Address != "" {
				uniqueAddrs[vip.Address] = struct{}{}
			}

			// The virtualIPTag is used by consul-k8s to store the ClusterIP for a service.
			// For services imported from a peer,the partition will be equal in all cases.
			if acl.EqualPartitions(e.Node.PartitionOrDefault(), cfgSnap.ProxyID.PartitionOrDefault()) {
				if vip := e.Service.TaggedAddresses[virtualIPTag]; vip.Address != "" {
					uniqueAddrs[vip.Address] = struct{}{}
				}
			}
		}
		if len(uniqueAddrs) > 2 {
			s.Logger.Debug("detected multiple virtual IPs for an upstream, all will be used to match traffic",
				"upstream", uid, "ip_count", len(uniqueAddrs))
		}

		// For every potential address we collected, create the appropriate address prefix to match on.
		// In this case we are matching on exact addresses, so the prefix is the address itself,
		// and the prefix length is based on whether it's IPv4 or IPv6.
		upstreamRouter.Match = makeRouterMatchFromAddrs(uniqueAddrs)

		// Only attach the filter chain if there are addresses to match on
		if upstreamRouter.Match != nil && len(upstreamRouter.Match.PrefixRanges) > 0 {
			outboundListener.Routers = append(outboundListener.Routers, upstreamRouter)
		}

	}

	if outboundListener != nil {
		// Add a passthrough for every mesh endpoint that can be dialed directly,
		// as opposed to via a virtual IP.
		var passthroughRouters []*pbmesh.Router

		for _, targets := range cfgSnap.ConnectProxy.PassthroughUpstreams {
			for tid, addrs := range targets {
				uid := proxycfg.NewUpstreamIDFromTargetID(tid)

				sni := connect.ServiceSNI(
					uid.Name, "", uid.NamespaceOrDefault(), uid.PartitionOrDefault(), cfgSnap.Datacenter, cfgSnap.Roots.TrustDomain)

				routerName := fmt.Sprintf("%s.%s.%s.%s", uid.Name, uid.NamespaceOrDefault(), uid.PartitionOrDefault(), cfgSnap.Datacenter)

				upstreamRouter, err := s.makeUpstreamRouter(routerOpts{
					//accessLogs:  &cfgSnap.Proxy.AccessLogs,
					clusterName: "passthrough~" + sni,
					filterName:  routerName,
					protocol:    "tcp",
				})
				if err != nil {
					return err
				}
				upstreamRouter.Match = makeRouterMatchFromAddrs(addrs)

				passthroughRouters = append(passthroughRouters, upstreamRouter)
			}
		}

		outboundListener.Routers = append(outboundListener.Routers, passthroughRouters...)

		// TODO(proxystate): move to xds
		// Filter chains are stable sorted to avoid draining if the list is provided out of order
		sort.SliceStable(outboundListener.Routers, func(i, j int) bool {
			si := ""
			sj := ""
			if len(outboundListener.Routers[i].Match.PrefixRanges) > 0 && outboundListener.Routers[i].Match.DestinationPort != nil {
				si += outboundListener.Routers[i].Match.PrefixRanges[0].AddressPrefix +
					"/" + strconv.Itoa(int(outboundListener.Routers[i].Match.PrefixRanges[0].PrefixLen.Value)) +
					":" + strconv.Itoa(int(outboundListener.Routers[i].Match.DestinationPort.Value))
			}
			if len(outboundListener.Routers[i].Match.ServerNames) > 0 && outboundListener.Routers[i].Match.DestinationPort != nil {
				si += outboundListener.Routers[i].Match.ServerNames[0] +
					":" + strconv.Itoa(int(outboundListener.Routers[i].Match.DestinationPort.Value))
			} else if outboundListener.Routers[i].Match.DestinationPort != nil {
				si += strconv.Itoa(int(outboundListener.Routers[i].Match.DestinationPort.Value))
			}

			if len(outboundListener.Routers[j].Match.PrefixRanges) > 0 && outboundListener.Routers[j].Match.DestinationPort != nil {
				sj += outboundListener.Routers[j].Match.PrefixRanges[0].AddressPrefix +
					"/" + strconv.Itoa(int(outboundListener.Routers[i].Match.PrefixRanges[0].PrefixLen.Value)) +
					":" + strconv.Itoa(int(outboundListener.Routers[i].Match.DestinationPort.Value))
			}
			if len(outboundListener.Routers[j].Match.ServerNames) > 0 && outboundListener.Routers[j].Match.DestinationPort != nil {
				sj += outboundListener.Routers[j].Match.ServerNames[0] +
					":" + strconv.Itoa(int(outboundListener.Routers[i].Match.DestinationPort.Value))
			} else if outboundListener.Routers[j].Match.DestinationPort != nil {
				sj += strconv.Itoa(int(outboundListener.Routers[i].Match.DestinationPort.Value))
			}

			return si < sj
		})

		// Add a catch-all filter chain that acts as a TCP proxy to destinations outside the mesh
		if meshConf := cfgSnap.MeshConfig(); meshConf == nil ||
			!meshConf.TransparentProxy.MeshDestinationsOnly {

			upstreamRouter, err := s.makeUpstreamRouter(routerOpts{
				//accessLogs:  &cfgSnap.Proxy.AccessLogs,
				clusterName: constants.OriginalDestinationClusterName,
				filterName:  constants.OriginalDestinationClusterName,
				protocol:    "tcp",
			})
			if err != nil {
				return err
			}
			outboundListener.DefaultRouter = upstreamRouter
		}

		// Only add the outbound listener if configured.
		if len(outboundListener.Routers) > 0 || outboundListener.DefaultRouter != nil {
			listeners = append(listeners, outboundListener)

		}
	}

	// Looping over explicit upstreams is only needed for prepared queries because they do not have discovery chains
	for uid, u := range cfgSnap.ConnectProxy.UpstreamConfig {
		if u.DestinationType != structs.UpstreamDestTypePreparedQuery {
			continue
		}

		cfg, err := structs.ParseUpstreamConfig(u.Config)
		if err != nil {
			// Don't hard fail on a config typo, just warn. The parse func returns
			// default config if there is an error so it's safe to continue.
			s.Logger.Warn("failed to parse", "upstream", uid, "error", err)
		}

		// If escape hatch is present, create a listener from it and move on to the next
		if cfg.EnvoyListenerJSON != "" {
			upstreamListener := &pbmesh.Listener{
				EscapeHatchListener: cfg.EnvoyListenerJSON,
			}
			listeners = append(listeners, upstreamListener)
			continue
		}

		opts := makeListenerOpts{
			name: uid.EnvoyID(),
			//accessLogs: cfgSnap.Proxy.AccessLogs,
			direction: pbmesh.Direction_DIRECTION_OUTBOUND,
			logger:    s.Logger,
			upstream:  u,
		}
		upstreamListener := makeListener(opts)
		upstreamListener.BalanceConnections = balanceConnections[cfg.BalanceOutboundConnections]

		upstreamRouter, err := s.makeUpstreamRouter(routerOpts{
			// TODO (SNI partition) add partition for upstream SNI
			//accessLogs:  &cfgSnap.Proxy.AccessLogs,
			clusterName: connect.UpstreamSNI(u, "", cfgSnap.Datacenter, cfgSnap.Roots.TrustDomain),
			filterName:  uid.EnvoyID(),
			routeName:   uid.EnvoyID(),
			protocol:    cfg.Protocol,
			//tracing:     tracing,
		})
		if err != nil {
			return err
		}
		upstreamListener.Routers = []*pbmesh.Router{
			upstreamRouter,
		}
		listeners = append(listeners, upstreamListener)
	}

	cfgSnap.Proxy.Expose.Finalize()
	paths := cfgSnap.Proxy.Expose.Paths

	// Add service health checks to the list of paths to create listeners for if needed
	if cfgSnap.Proxy.Expose.Checks {
		psid := structs.NewServiceID(cfgSnap.Proxy.DestinationServiceID, &cfgSnap.ProxyID.EnterpriseMeta)
		for _, check := range cfgSnap.ConnectProxy.WatchedServiceChecks[psid] {
			p, err := parseCheckPath(check)
			if err != nil {
				s.Logger.Warn("failed to create listener for", "check", check.CheckID, "error", err)
				continue
			}
			paths = append(paths, p)
		}
	}

	// Configure additional listener for exposed check paths
	for _, path := range paths {
		clusterName := xdscommon.LocalAppClusterName
		if path.LocalPathPort != cfgSnap.Proxy.LocalServicePort {
			clusterName = makeExposeClusterName(path.LocalPathPort)
		}

		l, err := s.makeExposedCheckListener(cfgSnap, clusterName, path)
		if err != nil {
			return err
		}
		listeners = append(listeners, l)
	}

	// Set listeners on the proxy state.
	s.proxyState.Listeners = listeners

	return nil
}

func makeRouterMatchFromAddrs(addrs map[string]struct{}) *pbmesh.Match {
	ranges := make([]*pbmesh.CidrRange, 0)

	for addr := range addrs {
		ip := net.ParseIP(addr)
		if ip == nil {
			continue
		}

		pfxLen := uint32(32)
		if ip.To4() == nil {
			pfxLen = 128
		}
		ranges = append(ranges, &pbmesh.CidrRange{
			AddressPrefix: addr,
			PrefixLen:     &wrapperspb.UInt32Value{Value: pfxLen},
		})
	}

	// The match rules are stable sorted to avoid draining if the list is provided out of order
	sort.SliceStable(ranges, func(i, j int) bool {
		return ranges[i].AddressPrefix < ranges[j].AddressPrefix
	})

	return &pbmesh.Match{
		PrefixRanges: ranges,
	}
}

func makeRouterMatchFromAddressWithPort(address string, port int) *pbmesh.Match {
	ranges := make([]*pbmesh.CidrRange, 0)

	ip := net.ParseIP(address)
	if ip == nil {
		if address != "" {
			return &pbmesh.Match{
				ServerNames:     []string{address},
				DestinationPort: &wrapperspb.UInt32Value{Value: uint32(port)},
			}
		}
		return &pbmesh.Match{
			DestinationPort: &wrapperspb.UInt32Value{Value: uint32(port)},
		}
	}

	pfxLen := uint32(32)
	if ip.To4() == nil {
		pfxLen = 128
	}
	ranges = append(ranges, &pbmesh.CidrRange{
		AddressPrefix: address,
		PrefixLen:     &wrapperspb.UInt32Value{Value: pfxLen},
	})

	return &pbmesh.Match{
		PrefixRanges:    ranges,
		DestinationPort: &wrapperspb.UInt32Value{Value: uint32(port)},
	}
}

func parseCheckPath(check structs.CheckType) (structs.ExposePath, error) {
	var path structs.ExposePath

	if check.HTTP != "" {
		path.Protocol = "http"

		// Get path and local port from original HTTP target
		u, err := url.Parse(check.HTTP)
		if err != nil {
			return path, fmt.Errorf("failed to parse url '%s': %v", check.HTTP, err)
		}
		path.Path = u.Path

		_, portStr, err := net.SplitHostPort(u.Host)
		if err != nil {
			return path, fmt.Errorf("failed to parse port from '%s': %v", check.HTTP, err)
		}
		path.LocalPathPort, err = strconv.Atoi(portStr)
		if err != nil {
			return path, fmt.Errorf("failed to parse port from '%s': %v", check.HTTP, err)
		}

		// Get listener port from proxied HTTP target
		u, err = url.Parse(check.ProxyHTTP)
		if err != nil {
			return path, fmt.Errorf("failed to parse url '%s': %v", check.ProxyHTTP, err)
		}

		_, portStr, err = net.SplitHostPort(u.Host)
		if err != nil {
			return path, fmt.Errorf("failed to parse port from '%s': %v", check.ProxyHTTP, err)
		}
		path.ListenerPort, err = strconv.Atoi(portStr)
		if err != nil {
			return path, fmt.Errorf("failed to parse port from '%s': %v", check.ProxyHTTP, err)
		}
	}

	if check.GRPC != "" {
		path.Path = "/grpc.health.v1.Health/Check"
		path.Protocol = "http2"

		// Get local port from original GRPC target of the form: host/service
		proxyServerAndService := strings.SplitN(check.GRPC, "/", 2)
		_, portStr, err := net.SplitHostPort(proxyServerAndService[0])
		if err != nil {
			return path, fmt.Errorf("failed to split host/port from '%s': %v", check.GRPC, err)
		}
		path.LocalPathPort, err = strconv.Atoi(portStr)
		if err != nil {
			return path, fmt.Errorf("failed to parse port from '%s': %v", check.GRPC, err)
		}

		// Get listener port from proxied GRPC target of the form: host/service
		proxyServerAndService = strings.SplitN(check.ProxyGRPC, "/", 2)
		_, portStr, err = net.SplitHostPort(proxyServerAndService[0])
		if err != nil {
			return path, fmt.Errorf("failed to split host/port from '%s': %v", check.ProxyGRPC, err)
		}
		path.ListenerPort, err = strconv.Atoi(portStr)
		if err != nil {
			return path, fmt.Errorf("failed to parse port from '%s': %v", check.ProxyGRPC, err)
		}
	}

	path.ParsedFromCheck = true

	return path, nil
}

// listenersFromSnapshotGateway returns the "listener" for a terminating-gateway or mesh-gateway service
func (s *ResourceGenerator) listenersFromSnapshotGateway(cfgSnap *proxycfg.ConfigSnapshot) ([]proto.Message, error) {
	cfg, err := config.ParseGatewayConfig(cfgSnap.Proxy.Config)
	if err != nil {
		// Don't hard fail on a config typo, just warn. The parse func returns
		// default config if there is an error so it's safe to continue.
		s.Logger.Warn("failed to parse Connect.Proxy.Config", "error", err)
	}

	// We'll collect all of the desired listeners first, and deduplicate them later.
	type namedAddress struct {
		name string
		structs.ServiceAddress
	}
	addrs := make([]namedAddress, 0)

	var resources []proto.Message
	if !cfg.NoDefaultBind {
		addr := cfgSnap.Address
		if addr == "" {
			addr = "0.0.0.0"
		}

		a := structs.ServiceAddress{
			Address: addr,
			Port:    cfgSnap.Port,
		}
		addrs = append(addrs, namedAddress{name: "default", ServiceAddress: a})
	}

	if cfg.BindTaggedAddresses {
		for name, addrCfg := range cfgSnap.TaggedAddresses {
			a := structs.ServiceAddress{
				Address: addrCfg.Address,
				Port:    addrCfg.Port,
			}
			addrs = append(addrs, namedAddress{name: name, ServiceAddress: a})
		}
	}

	for name, addrCfg := range cfg.BindAddresses {
		a := structs.ServiceAddress{
			Address: addrCfg.Address,
			Port:    addrCfg.Port,
		}
		addrs = append(addrs, namedAddress{name: name, ServiceAddress: a})
	}

	// Prevent invalid configurations of binding to the same port/addr twice
	// including with the any addresses
	//
	// Sort the list and then if two items share a service address, take the
	// first one to ensure we generate one listener per address and it's
	// stable.
	sort.Slice(addrs, func(i, j int) bool {
		return addrs[i].name < addrs[j].name
	})

	// Make listeners and deduplicate on the fly.
	seen := make(map[structs.ServiceAddress]bool)
	for _, a := range addrs {
		if seen[a.ServiceAddress] {
			continue
		}
		seen[a.ServiceAddress] = true

		var l *envoy_listener_v3.Listener

		// TODO(proxystate): gateways
		switch cfgSnap.Kind {
		//case structs.ServiceKindTerminatingGateway:
		//	l, err = s.makeTerminatingGatewayListener(cfgSnap, a.name, a.Address, a.Port)
		//	if err != nil {
		//		return nil, err
		//	}
		//case structs.ServiceKindAPIGateway:
		//	listeners, err := s.makeAPIGatewayListeners(a.Address, cfgSnap)
		//	if err != nil {
		//		return nil, err
		//	}
		//
		//	resources = append(resources, listeners...)
		//case structs.ServiceKindIngressGateway:
		//	listeners, err := s.makeIngressGatewayListeners(a.Address, cfgSnap)
		//	if err != nil {
		//		return nil, err
		//	}
		//	resources = append(resources, listeners...)
		//case structs.ServiceKindMeshGateway:
		//	l, err = s.makeMeshGatewayListener(a.name, a.Address, a.Port, cfgSnap)
		//	if err != nil {
		//		return nil, err
		//	}
		}
		if l != nil {
			resources = append(resources, l)
		}
	}
	return resources, err
}

// makeListener returns a listener with name and bind details set. Filters must
// be added before it's useful.
//
// Note on names: Envoy listeners attempt graceful transitions of connections
// when their config changes but that means they can't have their bind address
// or port changed in a running instance. Since our users might choose to change
// a bind address or port for the public or upstream listeners, we need to
// encode those into the unique name for the listener such that if the user
// changes them, we actually create a whole new listener on the new address and
// port. Envoy should take care of closing the old one once it sees it's no
// longer in the config.
type makeListenerOpts struct {
	addr string
	//accessLogs structs.AccessLogsConfig
	logger    hclog.Logger
	mode      string
	name      string
	path      string
	port      int
	direction pbmesh.Direction
	upstream  *structs.Upstream
}

func makeListener(opts makeListenerOpts) *pbmesh.Listener {
	if opts.upstream != nil && opts.upstream.LocalBindPort == 0 && opts.upstream.LocalBindSocketPath != "" {
		opts.path = opts.upstream.LocalBindSocketPath
		opts.mode = opts.upstream.LocalBindSocketMode
		return makePipeListener(opts)
	}
	if opts.upstream != nil {
		opts.port = opts.upstream.LocalBindPort
		opts.addr = opts.upstream.LocalBindAddress
		return makeListenerWithDefault(opts)
	}

	return makeListenerWithDefault(opts)
}

func makeListenerWithDefault(opts makeListenerOpts) *pbmesh.Listener {
	if opts.addr == "" {
		opts.addr = "127.0.0.1"
	}
	// TODO(proxystate): access logs will be added to top level IR, and used by xds code generation.
	//accessLog, err := accesslogs.MakeAccessLogs(&opts.accessLogs, true)
	//if err != nil && opts.logger != nil {
	//	// Since access logging is non-essential for routing, warn and move on
	//	opts.logger.Warn("error generating access log xds", err)
	//}
	return &pbmesh.Listener{
		Name: fmt.Sprintf("%s:%s:%d", opts.name, opts.addr, opts.port),
		//AccessLog:        accessLog,
		BindAddress: &pbmesh.Listener_IpPort{
			IpPort: &pbmesh.IPPortAddress{
				Ip:   opts.addr,
				Port: uint32(opts.port),
			},
		},
		Direction: opts.direction,
	}
}

func makePipeListener(opts makeListenerOpts) *pbmesh.Listener {
	// TODO(proxystate): access logs will be added to top level IR, and used by xds code generation.
	//accessLog, err := accesslogs.MakeAccessLogs(&opts.accessLogs, true)
	//if err != nil && opts.logger != nil {
	//	// Since access logging is non-essential for routing, warn and move on
	//	opts.logger.Warn("error generating access log xds", err)
	//}
	return &pbmesh.Listener{
		Name: fmt.Sprintf("%s:%s", opts.name, opts.path),
		//AccessLog:        accessLog,
		BindAddress: &pbmesh.Listener_UnixSocket{
			UnixSocket: &pbmesh.UnixSocketAddress{Path: opts.path, Mode: opts.mode},
		},
		Direction: pbmesh.Direction(opts.direction),
	}
}

// makeListenerFromUserConfig returns the listener config decoded from an
// arbitrary proto3 json format string or an error if it's invalid.
//
// For now we only support embedding in JSON strings because of the hcl parsing
// pain (see Background section in the comment for decode.HookWeakDecodeFromSlice).
// This may be fixed in decode.HookWeakDecodeFromSlice in the future.
//
// When we do that we can support just nesting the config directly into the
// JSON/hcl naturally but this is a stop-gap that gets us an escape hatch
// immediately. It's also probably not a bad thing to support long-term since
// any config generated by other systems will likely be in canonical protobuf
// from rather than our slight variant in JSON/hcl.
func makeListenerFromUserConfig(configJSON string) (*envoy_listener_v3.Listener, error) {
	// Type field is present so decode it as a anypb.Any
	var any anypb.Any
	if err := protojson.Unmarshal([]byte(configJSON), &any); err != nil {
		return nil, err
	}
	var l envoy_listener_v3.Listener
	if err := proto.Unmarshal(any.Value, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

func (s *ResourceGenerator) injectConnectionBalanceConfig(balanceType string, listener *envoy_listener_v3.Listener) {
	switch balanceType {
	case "":
		// Default with no balancing.
	case structs.ConnectionExactBalance:
		listener.ConnectionBalanceConfig = &envoy_listener_v3.Listener_ConnectionBalanceConfig{
			BalanceType: &envoy_listener_v3.Listener_ConnectionBalanceConfig_ExactBalance_{},
		}
	default:
		s.Logger.Warn("ignoring invalid connection balance option", "value", balanceType)
	}
}

// TODO(proxystate): add back when we do intentions
// Ensure that the first filter in each filter chain of a public listener is
// the authz filter to prevent unauthorized access.
//func (s *ResourceGenerator) injectConnectFilters(cfgSnap *proxycfg.ConfigSnapshot, listener *envoy_listener_v3.Listener) error {
//	authzFilter, err := makeRBACNetworkFilter(
//		cfgSnap.ConnectProxy.Intentions,
//		cfgSnap.IntentionDefaultAllow,
//		rbacLocalInfo{
//			trustDomain: cfgSnap.Roots.TrustDomain,
//			datacenter:  cfgSnap.Datacenter,
//			partition:   cfgSnap.ProxyID.PartitionOrDefault(),
//		},
//		cfgSnap.ConnectProxy.InboundPeerTrustBundles,
//	)
//	if err != nil {
//		return err
//	}
//
//	for idx := range listener.FilterChains {
//		// Insert our authz filter before any others
//		listener.FilterChains[idx].Filters =
//			append([]*envoy_listener_v3.Filter{
//				authzFilter,
//			}, listener.FilterChains[idx].Filters...)
//	}
//	return nil
//}

const (
	httpConnectionManagerOldName = "envoy.http_connection_manager"
	httpConnectionManagerNewName = "envoy.filters.network.http_connection_manager"
)

func extractRdsResourceNames(listener *envoy_listener_v3.Listener) ([]string, error) {
	var found []string

	for chainIdx, chain := range listener.FilterChains {
		for filterIdx, filter := range chain.Filters {
			if filter.Name != httpConnectionManagerNewName {
				continue
			}

			tc, ok := filter.ConfigType.(*envoy_listener_v3.Filter_TypedConfig)
			if !ok {
				return nil, fmt.Errorf(
					"filter chain %d has a %q filter %d with an unsupported config type: %T",
					chainIdx,
					filter.Name,
					filterIdx,
					filter.ConfigType,
				)
			}

			var hcm envoy_http_v3.HttpConnectionManager
			if err := tc.TypedConfig.UnmarshalTo(&hcm); err != nil {
				return nil, err
			}

			if hcm.RouteSpecifier == nil {
				continue
			}

			rds, ok := hcm.RouteSpecifier.(*envoy_http_v3.HttpConnectionManager_Rds)
			if !ok {
				continue
			}

			if rds.Rds == nil {
				continue
			}

			found = append(found, rds.Rds.RouteConfigName)
		}
	}

	return found, nil
}

// Locate the existing http connect manager L4 filter and inject our RBAC filter at the top.
func injectHTTPFilterOnFilterChains(
	listener *envoy_listener_v3.Listener,
	authzFilter *envoy_http_v3.HttpFilter,
) error {
	for chainIdx, chain := range listener.FilterChains {
		var (
			hcmFilter    *envoy_listener_v3.Filter
			hcmFilterIdx int
		)

		for filterIdx, filter := range chain.Filters {
			if filter.Name == httpConnectionManagerOldName ||
				filter.Name == httpConnectionManagerNewName {
				hcmFilter = filter
				hcmFilterIdx = filterIdx
				break
			}
		}
		if hcmFilter == nil {
			return fmt.Errorf(
				"filter chain %d lacks either a %q or %q filter",
				chainIdx,
				httpConnectionManagerOldName,
				httpConnectionManagerNewName,
			)
		}

		var hcm envoy_http_v3.HttpConnectionManager
		tc, ok := hcmFilter.ConfigType.(*envoy_listener_v3.Filter_TypedConfig)
		if !ok {
			return fmt.Errorf(
				"filter chain %d has a %q filter with an unsupported config type: %T",
				chainIdx,
				hcmFilter.Name,
				hcmFilter.ConfigType,
			)
		}

		if err := tc.TypedConfig.UnmarshalTo(&hcm); err != nil {
			return err
		}

		// Insert our authz filter before any others
		hcm.HttpFilters = append([]*envoy_http_v3.HttpFilter{
			authzFilter,
		}, hcm.HttpFilters...)

		// And persist the modified filter.
		newFilter, err := makeFilter(hcmFilter.Name, &hcm)
		if err != nil {
			return err
		}
		chain.Filters[hcmFilterIdx] = newFilter
	}

	return nil
}

// NOTE: This method MUST only be used for connect proxy public listeners,
// since TLS validation will be done against root certs for all peers
// that might dial this proxy.
func (s *ResourceGenerator) injectConnectTLSForPublicListener(cfgSnap *proxycfg.ConfigSnapshot, listener *pbmesh.Listener) error {
	transportSocket, err := s.createInboundMeshTLS(cfgSnap)
	if err != nil {
		return err
	}

	for idx := range listener.Routers {
		listener.Routers[idx].InboundTls = transportSocket
	}
	return nil
}

func getAlpnProtocols(protocol string) []string {
	var alpnProtocols []string

	switch protocol {
	case "grpc", "http2":
		alpnProtocols = append(alpnProtocols, "h2", "http/1.1")
	case "http":
		alpnProtocols = append(alpnProtocols, "http/1.1")
	}

	return alpnProtocols
}

func (s *ResourceGenerator) createInboundMeshTLS(cfgSnap *proxycfg.ConfigSnapshot) (*pbmesh.TransportSocket, error) {
	switch cfgSnap.Kind {
	case structs.ServiceKindConnectProxy:
	case structs.ServiceKindMeshGateway:
	default:
		return nil, fmt.Errorf("cannot inject peering trust bundles for kind %q", cfgSnap.Kind)
	}

	cfg, err := config.ParseProxyConfig(cfgSnap.Proxy.Config)
	if err != nil {
		// Don't hard fail on a config typo, just warn. The parse func returns
		// default config if there is an error so it's safe to continue.
		s.Logger.Warn("failed to parse Connect.Proxy.Config", "error", err)
	}

	// Add all trust bundle peer names, including local.
	trustBundlePeerNames := []string{"local"}
	for _, tb := range cfgSnap.PeeringTrustBundles() {
		trustBundlePeerNames = append(trustBundlePeerNames, tb.PeerName)
	}
	// Arbitrary UUID to reference the identity by.
	uuid := uuid.NewString()
	// Create the transport socket
	ts := &pbmesh.TransportSocket{}
	ts.ConnectionTls = &pbmesh.TransportSocket_InboundMesh{
		InboundMesh: &pbmesh.InboundMeshMTLS{
			IdentityKey: uuid,
			ValidationContext: &pbmesh.MeshInboundValidationContext{
				TrustBundlePeerNameKeys: trustBundlePeerNames,
			},
		},
	}
	s.proxyState.LeafCertificates[uuid] = &pbmesh.LeafCertificate{
		Cert: cfgSnap.Leaf().CertPEM,
		Key:  cfgSnap.Leaf().PrivateKeyPEM,
	}
	ts.TlsParameters = makeTLSParametersFromProxyTLSConfig(cfgSnap.MeshConfigTLSIncoming())
	ts.AlpnProtocols = getAlpnProtocols(cfg.Protocol)

	return ts, nil
}

func (s *ResourceGenerator) makeInboundListener(cfgSnap *proxycfg.ConfigSnapshot, name string) (*pbmesh.Listener, error) {
	l := &pbmesh.Listener{}
	l.Routers = make([]*pbmesh.Router, 0)
	var err error

	cfg, err := config.ParseProxyConfig(cfgSnap.Proxy.Config)
	if err != nil {
		// Don't hard fail on a config typo, just warn. The parse func returns
		// default config if there is an error so it's safe to continue.
		s.Logger.Warn("failed to parse Connect.Proxy.Config", "error", err)
	}

	// This controls if we do L4 or L7 intention checks.
	useHTTPFilter := structs.IsProtocolHTTPLike(cfg.Protocol)

	// TODO(proxystate): add top level escape hatch
	// Generate and return custom public listener from config if one was provided.
	//if cfg.PublicListenerJSON != "" {
	//	l, err = makeListenerFromUserConfig(cfg.PublicListenerJSON)
	//	if err != nil {
	//		return nil, err
	//	}
	//
	//	// For HTTP-like services attach an RBAC http filter and do a best-effort insert
	//	if useHTTPFilter {
	//		httpAuthzFilter, err := makeRBACHTTPFilter(
	//			cfgSnap.ConnectProxy.Intentions,
	//			cfgSnap.IntentionDefaultAllow,
	//			rbacLocalInfo{
	//				trustDomain: cfgSnap.Roots.TrustDomain,
	//				datacenter:  cfgSnap.Datacenter,
	//				partition:   cfgSnap.ProxyID.PartitionOrDefault(),
	//			},
	//			cfgSnap.ConnectProxy.InboundPeerTrustBundles,
	//		)
	//		if err != nil {
	//			return nil, err
	//		}
	//
	//		// Try our best to inject the HTTP RBAC filter.
	//		if err := injectHTTPFilterOnFilterChains(l, httpAuthzFilter); err != nil {
	//			s.Logger.Warn(
	//				"could not inject the HTTP RBAC filter to enforce intentions on user-provided "+
	//					"'envoy_public_listener_json' config; falling back on the RBAC network filter instead",
	//				"proxy", cfgSnap.ProxyID,
	//				"error", err,
	//			)
	//
	//			// If we get an error inject the RBAC network filter instead.
	//			useHTTPFilter = false
	//		}
	//	}
	//
	//	err := s.finalizePublicListenerFromConfig(l, cfgSnap, useHTTPFilter)
	//	if err != nil {
	//		return nil, fmt.Errorf("failed to attach Consul filters and TLS context to custom public listener: %v", err)
	//	}
	//	return l, nil
	//}

	// No JSON user config, use default listener address
	// Default to listening on all addresses, but override with bind address if one is set.
	addr := cfgSnap.Address
	if addr == "" {
		addr = "0.0.0.0"
	}
	if cfg.BindAddress != "" {
		addr = cfg.BindAddress
	}

	// Override with bind port if one is set, otherwise default to
	// proxy service's address
	port := cfgSnap.Port
	if cfg.BindPort != 0 {
		port = cfg.BindPort
	}

	opts := makeListenerOpts{
		name: name,
		//accessLogs: cfgSnap.Proxy.AccessLogs,
		addr:      addr,
		port:      port,
		direction: pbmesh.Direction_DIRECTION_INBOUND,
		logger:    s.Logger,
	}
	l = makeListener(opts)
	l.BalanceConnections = balanceConnections[cfg.BalanceInboundConnections]

	// TODO(proxystate): add top level escape hatch
	//var tracing *envoy_http_v3.HttpConnectionManager_Tracing
	//if cfg.ListenerTracingJSON != "" {
	//	if tracing, err = makeTracingFromUserConfig(cfg.ListenerTracingJSON); err != nil {
	//		s.Logger.Warn("failed to parse ListenerTracingJSON config", "error", err)
	//	}
	//}

	// make local app cluster router
	localAppRouter := &pbmesh.Router{}

	destOpts := destinationOpts{
		protocol:         cfg.Protocol,
		filterName:       name,
		routeName:        name,
		cluster:          xdscommon.LocalAppClusterName,
		requestTimeoutMs: cfg.LocalRequestTimeoutMs,
		idleTimeoutMs:    cfg.LocalIdleTimeoutMs,
		//tracing:          tracing,
		//accessLogs:       &cfgSnap.Proxy.AccessLogs,
		logger: s.Logger,
	}

	err = s.addRouterDestination(destOpts, localAppRouter)
	if err != nil {
		return nil, err
	}

	if useHTTPFilter {
		l7Dest := localAppRouter.GetL7()
		if l7Dest == nil {
			return nil, fmt.Errorf("l7 destination on inbound listener should not be empty")
		}
		l7Dest.AddEmptyIntention = true

		// TODO(proxystate): add intentions and jwt auth
		//jwtFilter, jwtFilterErr := makeJWTAuthFilter(cfgSnap.JWTProviders, cfgSnap.ConnectProxy.Intentions)
		//if jwtFilterErr != nil {
		//	return nil, jwtFilterErr
		//}
		//rbacFilter, err := makeRBACHTTPFilter(
		//	cfgSnap.ConnectProxy.Intentions,
		//	cfgSnap.IntentionDefaultAllow,
		//	rbacLocalInfo{
		//		trustDomain: cfgSnap.Roots.TrustDomain,
		//		datacenter:  cfgSnap.Datacenter,
		//		partition:   cfgSnap.ProxyID.PartitionOrDefault(),
		//	},
		//	cfgSnap.ConnectProxy.InboundPeerTrustBundles,
		//)
		//if err != nil {
		//	return nil, err
		//}
		//
		//filterOpts.httpAuthzFilters = []*envoy_http_v3.HttpFilter{rbacFilter}
		//
		//if jwtFilter != nil {
		//	filterOpts.httpAuthzFilters = append(filterOpts.httpAuthzFilters, jwtFilter)
		//}

		meshConfig := cfgSnap.MeshConfig()
		includeXFCC := meshConfig == nil || meshConfig.HTTP == nil || !meshConfig.HTTP.SanitizeXForwardedClientCert
		l7Dest.IncludeXfcc = includeXFCC
		l7Dest.Protocol = l7Protocols[cfg.Protocol]
		if cfg.MaxInboundConnections > 0 {
			l7Dest.MaxInboundConnections = uint64(cfg.MaxInboundConnections)
		}
	} else {
		l4Dest := localAppRouter.GetL4()
		if l4Dest == nil {
			return nil, fmt.Errorf("l4 destination on inbound listener should not be empty")
		}

		if cfg.MaxInboundConnections > 0 {
			l4Dest.MaxInboundConnections = uint64(cfg.MaxInboundConnections)
		}

		// TODO(proxystate): add intentions to l4 destination. This is currently done in finalizePublicListenerFromConfig.
		l4Dest.AddEmptyIntention = true
	}
	l.Routers = append(l.Routers, localAppRouter)

	err = s.finalizePublicListenerFromConfig(l, cfgSnap, useHTTPFilter)
	if err != nil {
		return nil, fmt.Errorf("failed to attach Consul filters and TLS context to custom public listener: %v", err)
	}

	// When permissive mTLS mode is enabled, include an additional filter chain
	// that matches on the `destination_port == <service port>`. Traffic sent
	// directly to the service port is passed through to the application
	// unmodified.
	if cfgSnap.Proxy.Mode == structs.ProxyModeTransparent &&
		cfgSnap.Proxy.MutualTLSMode == structs.MutualTLSModePermissive {
		router, err := makePermissiveRouter(cfgSnap, destOpts)
		if err != nil {
			return nil, fmt.Errorf("unable to add permissive mtls router: %w", err)
		}
		if router == nil {
			s.Logger.Debug("no service port defined for service in permissive mTLS mode; not adding filter chain for non-mTLS traffic")
		} else {
			l.Routers = append(l.Routers, router)

			// With tproxy, the REDIRECT iptables target rewrites the destination ip/port
			// to the proxy ip/port (e.g. 127.0.0.1:20000) for incoming packets.
			// We need the original_dst filter to recover the original destination address.
			l.Capabilities = append(l.Capabilities, pbmesh.Capability_CAPABILITY_TRANSPARENT)
		}
	}
	return l, err
}

func makePermissiveRouter(cfgSnap *proxycfg.ConfigSnapshot, opts destinationOpts) (*pbmesh.Router, error) {
	servicePort := cfgSnap.Proxy.LocalServicePort
	if servicePort <= 0 {
		// No service port means the service does not accept incoming traffic, so
		// the connect proxy does not need to listen for incoming non-mTLS traffic.
		return nil, nil
	}

	opts.statPrefix += "permissive_"
	dest, err := makeL4Destination(opts)
	if err != nil {
		return nil, err
	}

	router := &pbmesh.Router{
		Match: &pbmesh.Match{
			DestinationPort: &wrapperspb.UInt32Value{Value: uint32(servicePort)},
		},
		Destination: &pbmesh.Router_L4{L4: dest},
	}
	return router, nil
}

// finalizePublicListenerFromConfig is used for best-effort injection of Consul filter-chains onto listeners.
// This include L4 authorization filters and TLS context.
func (s *ResourceGenerator) finalizePublicListenerFromConfig(l *pbmesh.Listener, cfgSnap *proxycfg.ConfigSnapshot, useHTTPFilter bool) error {
	// TODO(proxystate): intentions
	//if !useHTTPFilter {
	//	// Best-effort injection of L4 intentions
	//	if err := s.injectConnectFilters(cfgSnap, l); err != nil {
	//		return nil
	//	}
	//}

	// Always apply TLS certificates
	if err := s.injectConnectTLSForPublicListener(cfgSnap, l); err != nil {
		return nil
	}

	return nil
}

func (s *ResourceGenerator) makeExposedCheckListener(cfgSnap *proxycfg.ConfigSnapshot, cluster string, path structs.ExposePath) (*pbmesh.Listener, error) {
	cfg, err := config.ParseProxyConfig(cfgSnap.Proxy.Config)
	if err != nil {
		// Don't hard fail on a config typo, just warn. The parse func returns
		// default config if there is an error so it's safe to continue.
		s.Logger.Warn("failed to parse Connect.Proxy.Config", "error", err)
	}

	// No user config, use default listener
	addr := cfgSnap.Address

	// Override with bind address if one is set, otherwise default to 0.0.0.0
	if cfg.BindAddress != "" {
		addr = cfg.BindAddress
	} else if addr == "" {
		addr = "0.0.0.0"
	}

	// Strip any special characters from path to make a valid and hopefully unique name
	r := regexp.MustCompile(`[^a-zA-Z0-9]+`)
	strippedPath := r.ReplaceAllString(path.Path, "")
	listenerName := fmt.Sprintf("exposed_path_%s", strippedPath)

	listenerOpts := makeListenerOpts{
		name: listenerName,
		//accessLogs: cfgSnap.Proxy.AccessLogs,
		addr:      addr,
		port:      path.ListenerPort,
		direction: pbmesh.Direction_DIRECTION_INBOUND,
		logger:    s.Logger,
	}
	l := makeListener(listenerOpts)

	filterName := fmt.Sprintf("exposed_path_filter_%s_%d", strippedPath, path.ListenerPort)

	destinationOpts := destinationOpts{
		useRDS:           false,
		protocol:         path.Protocol,
		filterName:       filterName,
		routeName:        filterName,
		cluster:          cluster,
		statPrefix:       "",
		routePath:        path.Path,
		httpAuthzFilters: nil,
		//accessLogs:       &cfgSnap.Proxy.AccessLogs,
		logger: s.Logger,
		// in the exposed check listener we don't set the tracing configuration
	}

	router := &pbmesh.Router{}
	err = s.addRouterDestination(destinationOpts, router)
	if err != nil {
		return nil, err
	}

	// For registered checks restrict traffic sources to localhost and Consul's advertise addr
	if path.ParsedFromCheck {

		// For the advertise addr we use a CidrRange that only matches one address
		advertise := s.CfgFetcher.AdvertiseAddrLAN()

		// Get prefix length based on whether address is ipv4 (32 bits) or ipv6 (128 bits)
		advertiseLen := 32
		ip := net.ParseIP(advertise)
		if ip != nil && strings.Contains(advertise, ":") {
			advertiseLen = 128
		}

		ranges := make([]*pbmesh.CidrRange, 0, 3)
		ranges = append(ranges,
			&pbmesh.CidrRange{AddressPrefix: "127.0.0.1", PrefixLen: &wrapperspb.UInt32Value{Value: 8}},
			&pbmesh.CidrRange{AddressPrefix: advertise, PrefixLen: &wrapperspb.UInt32Value{Value: uint32(advertiseLen)}},
		)

		if ok, err := kernelsupport.KernelSupportsIPv6(); err != nil {
			return nil, err
		} else if ok {
			ranges = append(ranges,
				&pbmesh.CidrRange{AddressPrefix: "::1", PrefixLen: &wrapperspb.UInt32Value{Value: 128}},
			)
		}

		router.Match = &pbmesh.Match{
			SourcePrefixRanges: ranges,
		}
	}

	l.Routers = []*pbmesh.Router{router}

	return l, err
}

// TODO(proxystate): commented out gateway functions since that will be a separate task
//func (s *ResourceGenerator) makeTerminatingGatewayListener(
//	cfgSnap *proxycfg.ConfigSnapshot,
//	name, addr string,
//	port int,
//) (*envoy_listener_v3.Listener, error) {
//
//	listenerOpts := makeListenerOpts{
//		name:       name,
//		accessLogs: cfgSnap.Proxy.AccessLogs,
//		addr:       addr,
//		port:       port,
//		direction:  envoy_core_v3.TrafficDirection_INBOUND,
//		logger:     s.Logger,
//	}
//	l := makeListener(listenerOpts)
//
//	tlsInspector, err := makeTLSInspectorListenerFilter()
//	if err != nil {
//		return nil, err
//	}
//	l.ListenerFilters = []*envoy_listener_v3.ListenerFilter{tlsInspector}
//
//	// Make a FilterChain for each linked service
//	// Match on the cluster name,
//	for _, svc := range cfgSnap.TerminatingGateway.ValidServices() {
//		clusterName := connect.ServiceSNI(svc.Name, "", svc.NamespaceOrDefault(), svc.PartitionOrDefault(), cfgSnap.Datacenter, cfgSnap.Roots.TrustDomain)
//
//		// Resolvers are optional.
//		resolver, hasResolver := cfgSnap.TerminatingGateway.ServiceResolvers[svc]
//
//		intentions := cfgSnap.TerminatingGateway.Intentions[svc]
//		svcConfig := cfgSnap.TerminatingGateway.ServiceConfigs[svc]
//
//		cfg, err := config.ParseProxyConfig(svcConfig.ProxyConfig)
//		if err != nil {
//			// Don't hard fail on a config typo, just warn. The parse func returns
//			// default config if there is an error so it's safe to continue.
//			s.Logger.Warn(
//				"failed to parse Connect.Proxy.Config for linked service",
//				"service", svc.String(),
//				"error", err,
//			)
//		}
//
//		opts := terminatingGatewayFilterChainOpts{
//			cluster:    clusterName,
//			service:    svc,
//			intentions: intentions,
//			protocol:   cfg.Protocol,
//		}
//
//		clusterChain, err := s.makeFilterChainTerminatingGateway(cfgSnap, opts)
//		if err != nil {
//			return nil, fmt.Errorf("failed to make filter chain for cluster %q: %v", clusterName, err)
//		}
//		l.FilterChains = append(l.FilterChains, clusterChain)
//
//		// if there is a service-resolver for this service then also setup subset filter chains for it
//		if hasResolver {
//			// generate 1 filter chain for each service subset
//			for subsetName := range resolver.Subsets {
//				subsetClusterName := connect.ServiceSNI(svc.Name, subsetName, svc.NamespaceOrDefault(), svc.PartitionOrDefault(), cfgSnap.Datacenter, cfgSnap.Roots.TrustDomain)
//
//				opts.cluster = subsetClusterName
//				subsetClusterChain, err := s.makeFilterChainTerminatingGateway(cfgSnap, opts)
//				if err != nil {
//					return nil, fmt.Errorf("failed to make filter chain for cluster %q: %v", subsetClusterName, err)
//				}
//				l.FilterChains = append(l.FilterChains, subsetClusterChain)
//			}
//		}
//	}
//
//	for _, svc := range cfgSnap.TerminatingGateway.ValidDestinations() {
//		intentions := cfgSnap.TerminatingGateway.Intentions[svc]
//		svcConfig := cfgSnap.TerminatingGateway.ServiceConfigs[svc]
//
//		cfg, err := config.ParseProxyConfig(svcConfig.ProxyConfig)
//		if err != nil {
//			// Don't hard fail on a config typo, just warn. The parse func returns
//			// default config if there is an error so it's safe to continue.
//			s.Logger.Warn(
//				"failed to parse Connect.Proxy.Config for linked destination",
//				"destination", svc.String(),
//				"error", err,
//			)
//		}
//
//		var dest *structs.DestinationConfig
//		dest = &svcConfig.Destination
//
//		opts := terminatingGatewayFilterChainOpts{
//			service:    svc,
//			intentions: intentions,
//			protocol:   cfg.Protocol,
//			port:       dest.Port,
//		}
//		for _, address := range dest.Addresses {
//			clusterName := clusterNameForDestination(cfgSnap, svc.Name, address, svc.NamespaceOrDefault(), svc.PartitionOrDefault())
//
//			opts.cluster = clusterName
//			opts.address = address
//			clusterChain, err := s.makeFilterChainTerminatingGateway(cfgSnap, opts)
//			if err != nil {
//				return nil, fmt.Errorf("failed to make filter chain for cluster %q: %v", clusterName, err)
//			}
//			l.FilterChains = append(l.FilterChains, clusterChain)
//		}
//
//	}
//
//	// Before we add the fallback, sort these chains by the matched name. All
//	// of these filter chains are independent, but envoy requires them to be in
//	// some order. If we put them in a random order then every xDS iteration
//	// envoy will force the listener to be replaced. Sorting these has no
//	// effect on how they operate, but it does mean that we won't churn
//	// listeners at idle.
//	sort.Slice(l.FilterChains, func(i, j int) bool {
//		return l.FilterChains[i].FilterChainMatch.ServerNames[0] < l.FilterChains[j].FilterChainMatch.ServerNames[0]
//	})
//
//	// This fallback catch-all filter ensures a listener will be present for health checks to pass
//	// Envoy will reset these connections since known endpoints are caught by filter chain matches above
//	filterOpts := listenerFilterOpts{
//		accessLogs: &cfgSnap.Proxy.AccessLogs,
//		cluster:    "",
//		filterName: name,
//		logger:     s.Logger,
//		statPrefix: "terminating_gateway.",
//	}
//	tcpProxy, err := makeL4Destination(filterOpts)
//	if err != nil {
//		return nil, err
//	}
//
//	sniCluster, err := makeSNIClusterFilter()
//	if err != nil {
//		return nil, err
//	}
//
//	fallback := &envoy_listener_v3.FilterChain{
//		Filters: []*envoy_listener_v3.Filter{
//			sniCluster,
//			tcpProxy,
//		},
//	}
//	l.FilterChains = append(l.FilterChains, fallback)
//
//	return l, nil
//}
//
//type terminatingGatewayFilterChainOpts struct {
//	cluster    string
//	service    structs.ServiceName
//	intentions structs.SimplifiedIntentions
//	protocol   string
//	address    string // only valid for destination listeners
//	port       int    // only valid for destination listeners
//}
//
//func (s *ResourceGenerator) makeFilterChainTerminatingGateway(cfgSnap *proxycfg.ConfigSnapshot, tgtwyOpts terminatingGatewayFilterChainOpts) (*envoy_listener_v3.FilterChain, error) {
//	tlsContext := &envoy_tls_v3.DownstreamTlsContext{
//		CommonTlsContext: makeCommonTLSContext(
//			cfgSnap.TerminatingGateway.ServiceLeaves[tgtwyOpts.service],
//			cfgSnap.RootPEMs(),
//			makeTLSParametersFromProxyTLSConfig(cfgSnap.MeshConfigTLSIncoming()),
//		),
//		RequireClientCertificate: &wrapperspb.BoolValue{Value: true},
//	}
//	transportSocket, err := makeDownstreamTLSTransportSocket(tlsContext)
//	if err != nil {
//		return nil, err
//	}
//
//	filterChain := &envoy_listener_v3.FilterChain{
//		FilterChainMatch: makeSNIFilterChainMatch(tgtwyOpts.cluster),
//		Filters:          make([]*envoy_listener_v3.Filter, 0, 3),
//		TransportSocket:  transportSocket,
//	}
//
//	// This controls if we do L4 or L7 intention checks.
//	useHTTPFilter := structs.IsProtocolHTTPLike(tgtwyOpts.protocol)
//
//	// If this is L4, the first filter we setup is to do intention checks.
//	if !useHTTPFilter {
//		authFilter, err := makeRBACNetworkFilter(
//			tgtwyOpts.intentions,
//			cfgSnap.IntentionDefaultAllow,
//			rbacLocalInfo{
//				trustDomain: cfgSnap.Roots.TrustDomain,
//				datacenter:  cfgSnap.Datacenter,
//				partition:   cfgSnap.ProxyID.PartitionOrDefault(),
//			},
//			nil, // TODO(peering): verify intentions w peers don't apply to terminatingGateway
//		)
//		if err != nil {
//			return nil, err
//		}
//		filterChain.Filters = append(filterChain.Filters, authFilter)
//	}
//
//	proxyCfg, err := config.ParseProxyConfig(cfgSnap.Proxy.Config)
//	if err != nil {
//		// Don't hard fail on a config typo, just warn. The parse func returns
//		// default config if there is an error so it's safe to continue.
//		s.Logger.Warn("failed to parse Connect.Proxy.Config", "error", err)
//	}
//	var tracing *envoy_http_v3.HttpConnectionManager_Tracing
//	if proxyCfg.ListenerTracingJSON != "" {
//		if tracing, err = makeTracingFromUserConfig(proxyCfg.ListenerTracingJSON); err != nil {
//			s.Logger.Warn("failed to parse ListenerTracingJSON config", "error", err)
//		}
//	}
//
//	// Lastly we setup the actual proxying component. For L4 this is a straight
//	// tcp proxy. For L7 this is a very hands-off HTTP proxy just to inject an
//	// HTTP filter to do intention checks here instead.
//	opts := listenerFilterOpts{
//		protocol:   tgtwyOpts.protocol,
//		filterName: fmt.Sprintf("%s.%s.%s.%s", tgtwyOpts.service.Name, tgtwyOpts.service.NamespaceOrDefault(), tgtwyOpts.service.PartitionOrDefault(), cfgSnap.Datacenter),
//		routeName:  tgtwyOpts.cluster, // Set cluster name for route config since each will have its own
//		cluster:    tgtwyOpts.cluster,
//		statPrefix: "upstream.",
//		routePath:  "",
//		tracing:    tracing,
//		accessLogs: &cfgSnap.Proxy.AccessLogs,
//		logger:     s.Logger,
//	}
//
//	if useHTTPFilter {
//		var err error
//		rbacFilter, err := makeRBACHTTPFilter(
//			tgtwyOpts.intentions,
//			cfgSnap.IntentionDefaultAllow,
//			rbacLocalInfo{
//				trustDomain: cfgSnap.Roots.TrustDomain,
//				datacenter:  cfgSnap.Datacenter,
//				partition:   cfgSnap.ProxyID.PartitionOrDefault(),
//			},
//			nil, // TODO(peering): verify intentions w peers don't apply to terminatingGateway
//		)
//		if err != nil {
//			return nil, err
//		}
//
//		opts.httpAuthzFilters = []*envoy_http_v3.HttpFilter{rbacFilter}
//
//		opts.cluster = ""
//		opts.useRDS = true
//
//		if meshConfig := cfgSnap.MeshConfig(); meshConfig == nil || meshConfig.HTTP == nil || !meshConfig.HTTP.SanitizeXForwardedClientCert {
//			opts.forwardClientDetails = true
//			// This assumes that we have a client cert (mTLS) (implied by the context of this function)
//			opts.forwardClientPolicy = envoy_http_v3.HttpConnectionManager_APPEND_FORWARD
//		}
//	}
//
//	filter, err := makeListenerFilter(opts)
//	if err != nil {
//		s.Logger.Error("failed to make listener", "cluster", tgtwyOpts.cluster, "error", err)
//		return nil, err
//	}
//	filterChain.Filters = append(filterChain.Filters, filter)
//
//	return filterChain, nil
//}
//
//func (s *ResourceGenerator) makeMeshGatewayListener(name, addr string, port int, cfgSnap *proxycfg.ConfigSnapshot) (*envoy_listener_v3.Listener, error) {
//	tlsInspector, err := makeTLSInspectorListenerFilter()
//	if err != nil {
//		return nil, err
//	}
//
//	sniCluster, err := makeSNIClusterFilter()
//	if err != nil {
//		return nil, err
//	}
//
//	// The cluster name here doesn't matter as the sni_cluster
//	// filter will fill it in for us.
//	filterOpts := listenerFilterOpts{
//		accessLogs: &cfgSnap.Proxy.AccessLogs,
//		cluster:    "",
//		filterName: name,
//		logger:     s.Logger,
//		statPrefix: "mesh_gateway_local.",
//	}
//	tcpProxy, err := makeL4Destination(filterOpts)
//	if err != nil {
//		return nil, err
//	}
//
//	sniClusterChain := &envoy_listener_v3.FilterChain{
//		Filters: []*envoy_listener_v3.Filter{
//			sniCluster,
//			tcpProxy,
//		},
//	}
//
//	opts := makeListenerOpts{
//		name:       name,
//		accessLogs: cfgSnap.Proxy.AccessLogs,
//		addr:       addr,
//		port:       port,
//		direction:  envoy_core_v3.TrafficDirection_UNSPECIFIED,
//		logger:     s.Logger,
//	}
//	l := makeListener(opts)
//	l.ListenerFilters = []*envoy_listener_v3.ListenerFilter{tlsInspector}
//
//	for _, svc := range cfgSnap.MeshGatewayValidExportedServices() {
//		peerNames := cfgSnap.MeshGateway.ExportedServicesWithPeers[svc]
//		chain := cfgSnap.MeshGateway.DiscoveryChain[svc]
//
//		filterChain, err := s.makeMeshGatewayPeerFilterChain(cfgSnap, svc, peerNames, chain)
//		if err != nil {
//			return nil, err
//		} else if filterChain == nil {
//			continue
//		}
//
//		l.FilterChains = append(l.FilterChains, filterChain)
//	}
//
//	// We need 1 Filter Chain per remote cluster
//	keys := cfgSnap.MeshGateway.GatewayKeys()
//	for _, key := range keys {
//		if key.Matches(cfgSnap.Datacenter, cfgSnap.ProxyID.PartitionOrEmpty()) {
//			continue // skip local
//		}
//
//		clusterName := connect.GatewaySNI(key.Datacenter, key.Partition, cfgSnap.Roots.TrustDomain)
//		filterName := fmt.Sprintf("%s.%s", name, key.String())
//
//		filterOpts := listenerFilterOpts{
//			accessLogs: &cfgSnap.Proxy.AccessLogs,
//			cluster:    clusterName,
//			filterName: filterName,
//			logger:     s.Logger,
//			statPrefix: "mesh_gateway_remote.",
//		}
//		dcTCPProxy, err := makeL4Destination(filterOpts)
//		if err != nil {
//			return nil, err
//		}
//
//		l.FilterChains = append(l.FilterChains, &envoy_listener_v3.FilterChain{
//			FilterChainMatch: &envoy_listener_v3.FilterChainMatch{
//				ServerNames: []string{fmt.Sprintf("*.%s", clusterName)},
//			},
//			Filters: []*envoy_listener_v3.Filter{
//				dcTCPProxy,
//			},
//		})
//	}
//
//	// --------
//	// WAN Federation over mesh gateways
//	// --------
//
//	if cfgSnap.ProxyID.InDefaultPartition() &&
//		cfgSnap.ServiceMeta[structs.MetaWANFederationKey] == "1" &&
//		cfgSnap.ServerSNIFn != nil {
//
//		for _, key := range keys {
//			if key.Datacenter == cfgSnap.Datacenter {
//				continue // skip local
//			}
//			clusterName := cfgSnap.ServerSNIFn(key.Datacenter, "")
//			filterName := fmt.Sprintf("%s.%s", name, key.String())
//			filterOpts := listenerFilterOpts{
//				accessLogs: &cfgSnap.Proxy.AccessLogs,
//				cluster:    clusterName,
//				filterName: filterName,
//				logger:     s.Logger,
//				statPrefix: "mesh_gateway_remote.",
//			}
//			dcTCPProxy, err := makeL4Destination(filterOpts)
//			if err != nil {
//				return nil, err
//			}
//
//			l.FilterChains = append(l.FilterChains, &envoy_listener_v3.FilterChain{
//				FilterChainMatch: &envoy_listener_v3.FilterChainMatch{
//					ServerNames: []string{fmt.Sprintf("*.%s", clusterName)},
//				},
//				Filters: []*envoy_listener_v3.Filter{
//					dcTCPProxy,
//				},
//			})
//		}
//
//		// Wildcard all flavors to each server.
//		servers, _ := cfgSnap.MeshGateway.WatchedLocalServers.Get(structs.ConsulServiceName)
//		for _, srv := range servers {
//			clusterName := cfgSnap.ServerSNIFn(cfgSnap.Datacenter, srv.Node.Node)
//
//			filterName := fmt.Sprintf("%s.%s", name, cfgSnap.Datacenter)
//			filterOpts := listenerFilterOpts{
//				accessLogs: &cfgSnap.Proxy.AccessLogs,
//				cluster:    clusterName,
//				filterName: filterName,
//				logger:     s.Logger,
//				statPrefix: "mesh_gateway_local_server.",
//			}
//			dcTCPProxy, err := makeL4Destination(filterOpts)
//			if err != nil {
//				return nil, err
//			}
//
//			l.FilterChains = append(l.FilterChains, &envoy_listener_v3.FilterChain{
//				FilterChainMatch: &envoy_listener_v3.FilterChainMatch{
//					ServerNames: []string{clusterName},
//				},
//				Filters: []*envoy_listener_v3.Filter{
//					dcTCPProxy,
//				},
//			})
//		}
//	}
//
//	// --------
//	// Peering control plane
//	// --------
//
//	// Create a single filter chain for local servers to be dialed by peers.
//	// When peering through gateways we load balance across the local servers. They cannot be addressed individually.
//	if cfgSnap.MeshConfig().PeerThroughMeshGateways() {
//		servers, _ := cfgSnap.MeshGateway.WatchedLocalServers.Get(structs.ConsulServiceName)
//
//		// Peering control-plane traffic can only ever be handled by the local leader.
//		// We avoid routing to read replicas since they will never be Raft voters.
//		if haveVoters(servers) {
//			clusterName := connect.PeeringServerSAN(cfgSnap.Datacenter, cfgSnap.Roots.TrustDomain)
//			filterName := fmt.Sprintf("%s.%s", name, cfgSnap.Datacenter)
//
//			filterOpts := listenerFilterOpts{
//				accessLogs: &cfgSnap.Proxy.AccessLogs,
//				cluster:    clusterName,
//				filterName: filterName,
//				logger:     s.Logger,
//				statPrefix: "mesh_gateway_local_peering_server.",
//			}
//			filter, err := makeL4Destination(filterOpts)
//			if err != nil {
//				return nil, err
//			}
//
//			l.FilterChains = append(l.FilterChains, &envoy_listener_v3.FilterChain{
//				FilterChainMatch: &envoy_listener_v3.FilterChainMatch{
//					ServerNames: []string{clusterName},
//				},
//				Filters: []*envoy_listener_v3.Filter{
//					filter,
//				},
//			})
//		}
//	}
//
//	// Create a filter chain per outbound peer server cluster. Listen for the SNI provided
//	// as the peer's ServerName.
//	var peerServerFilterChains []*envoy_listener_v3.FilterChain
//	for name := range cfgSnap.MeshGateway.PeerServers {
//
//		filterOpts := listenerFilterOpts{
//			accessLogs: &cfgSnap.Proxy.AccessLogs,
//			cluster:    name,
//			filterName: name,
//			logger:     s.Logger,
//			statPrefix: "mesh_gateway_remote_peering_servers.",
//		}
//		dcTCPProxy, err := makeL4Destination(filterOpts)
//		if err != nil {
//			return nil, err
//		}
//
//		peerServerFilterChains = append(peerServerFilterChains, &envoy_listener_v3.FilterChain{
//			FilterChainMatch: makeSNIFilterChainMatch(name),
//			Filters: []*envoy_listener_v3.Filter{
//				dcTCPProxy,
//			},
//		})
//	}
//
//	// Sort so the output is stable and the listener doesn't get drained
//	sort.Slice(peerServerFilterChains, func(i, j int) bool {
//		return peerServerFilterChains[i].FilterChainMatch.ServerNames[0] < peerServerFilterChains[j].FilterChainMatch.ServerNames[0]
//	})
//	l.FilterChains = append(l.FilterChains, peerServerFilterChains...)
//
//	// This needs to get tacked on at the end as it has no
//	// matching and will act as a catch all
//	l.FilterChains = append(l.FilterChains, sniClusterChain)
//
//	return l, nil
//}
//
//func (s *ResourceGenerator) makeMeshGatewayPeerFilterChain(
//	cfgSnap *proxycfg.ConfigSnapshot,
//	svc structs.ServiceName,
//	peerNames []string,
//	chain *structs.CompiledDiscoveryChain,
//) (*envoy_listener_v3.FilterChain, error) {
//	var (
//		useHTTPFilter = structs.IsProtocolHTTPLike(chain.Protocol)
//		// RDS, Envoy's Route Discovery Service, is only used for HTTP services.
//		useRDS = useHTTPFilter
//	)
//
//	if useHTTPFilter && cfgSnap.MeshGateway.Leaf == nil {
//		return nil, nil // ignore; not ready
//	}
//
//	var clusterName string
//	if !useRDS {
//		// When not using RDS we must generate a cluster name to attach to the filter chain.
//		// With RDS, cluster names get attached to the dynamic routes instead.
//		target, err := simpleChainTarget(chain)
//		if err != nil {
//			return nil, err
//		}
//		clusterName = meshGatewayExportedClusterNamePrefix + naming.CustomizeClusterName(target.Name, chain)
//	}
//
//	uid := proxycfg.NewUpstreamIDFromServiceName(svc)
//
//	filterName := fmt.Sprintf("%s.%s.%s.%s", chain.ServiceName, chain.Namespace, chain.Partition, chain.Datacenter)
//
//	filterChain, err := s.makeUpstreamRouter(routerOpts{
//		accessLogs:           &cfgSnap.Proxy.AccessLogs,
//		routeName:            uid.EnvoyID(),
//		clusterName:          clusterName,
//		filterName:           filterName,
//		protocol:             chain.Protocol,
//		useRDS:               useRDS,
//		statPrefix:           "mesh_gateway_local_peered.",
//		forwardClientDetails: true,
//		forwardClientPolicy:  envoy_http_v3.HttpConnectionManager_SANITIZE_SET,
//	})
//	if err != nil {
//		return nil, err
//	}
//
//	var peeredServerNames []string
//	for _, peerName := range peerNames {
//		peeredSNI := connect.PeeredServiceSNI(
//			svc.Name,
//			svc.NamespaceOrDefault(),
//			svc.PartitionOrDefault(),
//			peerName,
//			cfgSnap.Roots.TrustDomain,
//		)
//		peeredServerNames = append(peeredServerNames, peeredSNI)
//	}
//	filterChain.FilterChainMatch = &envoy_listener_v3.FilterChainMatch{
//		ServerNames: peeredServerNames,
//	}
//
//	if useHTTPFilter {
//		// We only terminate TLS if we're doing an L7 proxy.
//		var peerBundles []*pbpeering.PeeringTrustBundle
//		for _, bundle := range cfgSnap.MeshGateway.PeeringTrustBundles {
//			if stringslice.Contains(peerNames, bundle.PeerName) {
//				peerBundles = append(peerBundles, bundle)
//			}
//		}
//
//		peeredTransportSocket, err := createDownstreamTransportSocketForConnectTLS(cfgSnap, peerBundles)
//		if err != nil {
//			return nil, err
//		}
//		filterChain.TransportSocket = peeredTransportSocket
//	}
//
//	return filterChain, nil
//}

type routerOpts struct {
	//accessLogs           *structs.AccessLogsConfig
	routeName   string
	clusterName string
	filterName  string
	protocol    string
	useRDS      bool
	//tlsContext           *envoy_tls_v3.DownstreamTlsContext
	statPrefix           string
	forwardClientDetails bool
	forwardClientPolicy  envoy_http_v3.HttpConnectionManager_ForwardClientCertDetails
	//tracing              *envoy_http_v3.HttpConnectionManager_Tracing
}

func (g *ResourceGenerator) makeUpstreamRouter(opts routerOpts) (*pbmesh.Router, error) {
	if opts.statPrefix == "" {
		opts.statPrefix = "upstream."
	}

	router := &pbmesh.Router{}

	err := g.addRouterDestination(destinationOpts{
		useRDS:               opts.useRDS,
		protocol:             opts.protocol,
		filterName:           opts.filterName,
		routeName:            opts.routeName,
		cluster:              opts.clusterName,
		statPrefix:           opts.statPrefix,
		forwardClientDetails: opts.forwardClientDetails,
		forwardClientPolicy:  opts.forwardClientPolicy,
		//tracing:              opts.tracing,
		//accessLogs:           opts.accessLogs,
		logger: g.Logger,
	}, router)
	if err != nil {
		return nil, err
	}

	// TODO(proxystate): never used
	//transportSocket, err := makeDownstreamTLSTransportSocket(opts.tlsContext)
	//if err != nil {
	//	return nil, err
	//}
	//router.InboundTls = transportSocket

	return router, nil
}

// simpleChainTarget returns the discovery target for a chain with a single node.
// A chain can have a single target if it is for a TCP service or an HTTP service without
// multiple splits/routes/failovers.
func simpleChainTarget(chain *structs.CompiledDiscoveryChain) (*structs.DiscoveryTarget, error) {
	startNode := chain.Nodes[chain.StartNode]
	if startNode == nil {
		return nil, fmt.Errorf("missing first node in compiled discovery chain for: %s", chain.ServiceName)
	}
	if startNode.Type != structs.DiscoveryGraphNodeTypeResolver {
		return nil, fmt.Errorf("expected discovery chain with single node, found unexpected start node: %s", startNode.Type)
	}
	targetID := startNode.Resolver.Target
	return chain.Targets[targetID], nil
}

func (s *ResourceGenerator) getAndModifyUpstreamConfigForListener(
	uid proxycfg.UpstreamID,
	u *structs.Upstream,
	chain *structs.CompiledDiscoveryChain,
) structs.UpstreamConfig {
	var (
		cfg structs.UpstreamConfig
		err error
	)

	configMap := make(map[string]interface{})
	if u != nil {
		configMap = u.Config
	}
	if chain == nil || chain.Default {
		cfg, err = structs.ParseUpstreamConfigNoDefaults(configMap)
		if err != nil {
			// Don't hard fail on a config typo, just warn. The parse func returns
			// default config if there is an error so it's safe to continue.
			s.Logger.Warn("failed to parse", "upstream", uid, "error", err)
		}
	} else {
		// Use NoDefaults here so that we can set the protocol to the chain
		// protocol if necessary
		cfg, err = structs.ParseUpstreamConfigNoDefaults(configMap)
		if err != nil {
			// Don't hard fail on a config typo, just warn. The parse func returns
			// default config if there is an error so it's safe to continue.
			s.Logger.Warn("failed to parse", "upstream", uid, "error", err)
		}

		if cfg.EnvoyListenerJSON != "" {
			s.Logger.Warn("ignoring escape hatch setting because already configured for",
				"discovery chain", chain.ServiceName, "upstream", uid, "config", "envoy_listener_json")

			// Remove from config struct so we don't use it later on
			cfg.EnvoyListenerJSON = ""
		}
	}
	protocol := cfg.Protocol
	if chain != nil {
		if protocol == "" {
			protocol = chain.Protocol
		}
		if protocol == "" {
			protocol = "tcp"
		}
	} else {
		protocol = "tcp"
	}

	// set back on the config so that we can use it from return value
	cfg.Protocol = protocol

	return cfg
}

func (s *ResourceGenerator) getAndModifyUpstreamConfigForPeeredListener(
	uid proxycfg.UpstreamID,
	u *structs.Upstream,
	peerMeta structs.PeeringServiceMeta,
) structs.UpstreamConfig {
	var (
		cfg structs.UpstreamConfig
		err error
	)

	configMap := make(map[string]interface{})
	if u != nil {
		configMap = u.Config
	}

	cfg, err = structs.ParseUpstreamConfigNoDefaults(configMap)
	if err != nil {
		// Don't hard fail on a config typo, just warn. The parse func returns
		// default config if there is an error so it's safe to continue.
		s.Logger.Warn("failed to parse", "upstream", uid, "error", err)
	}

	// Ignore the configured protocol for peer upstreams, since it is defined by the remote
	// cluster, which we cannot control.
	protocol := peerMeta.Protocol
	if protocol == "" {
		protocol = "tcp"
	}

	// set back on the config so that we can use it from return value
	cfg.Protocol = protocol

	if cfg.ConnectTimeoutMs == 0 {
		cfg.ConnectTimeoutMs = 5000
	}

	if cfg.MeshGateway.Mode == "" && u != nil {
		cfg.MeshGateway = u.MeshGateway
	}

	return cfg
}

type destinationOpts struct {
	// All listener filters
	// TODO(proxystate): access logs support will be added later
	//accessLogs *structs.AccessLogsConfig
	cluster    string
	filterName string
	logger     hclog.Logger
	protocol   string
	statPrefix string

	// HTTP listener filter options
	forwardClientDetails bool
	forwardClientPolicy  envoy_http_v3.HttpConnectionManager_ForwardClientCertDetails
	httpAuthzFilters     []*envoy_http_v3.HttpFilter
	idleTimeoutMs        *int
	requestTimeoutMs     *int
	routeName            string
	routePath            string
	// TODO(proxystate): tracing support will be added later
	//tracing              *envoy_http_v3.HttpConnectionManager_Tracing
	useRDS bool
}

func (g *ResourceGenerator) addRouterDestination(opts destinationOpts, router *pbmesh.Router) error {
	switch opts.protocol {
	case "grpc", "http2", "http":
		dest, err := g.makeL7Destination(opts)
		if err != nil {
			return err
		}
		router.Destination = &pbmesh.Router_L7{
			L7: dest,
		}
		return nil
	case "tcp":
		fallthrough
	default:
		if opts.useRDS {
			return fmt.Errorf("RDS is not compatible with the tcp proxy filter")
		} else if opts.cluster == "" {
			return fmt.Errorf("cluster name is required for a tcp proxy filter")
		}
		dest, err := makeL4Destination(opts)
		if err != nil {
			return err
		}
		router.Destination = &pbmesh.Router_L4{
			L4: dest,
		}
		return nil
	}
	return nil
}

func makeTLSInspectorListenerFilter() (*envoy_listener_v3.ListenerFilter, error) {
	return makeEnvoyListenerFilter("envoy.filters.listener.tls_inspector", &envoy_tls_inspector_v3.TlsInspector{})
}

func makeHTTPInspectorListenerFilter() (*envoy_listener_v3.ListenerFilter, error) {
	return makeEnvoyListenerFilter("envoy.filters.listener.http_inspector", &envoy_extensions_filters_listener_http_inspector_v3.HttpInspector{})
}

func makeSNIFilterChainMatch(sniMatches ...string) *envoy_listener_v3.FilterChainMatch {
	if sniMatches == nil {
		return nil
	}
	return &envoy_listener_v3.FilterChainMatch{
		ServerNames: sniMatches,
	}
}

func makeSNIClusterFilter() (*envoy_listener_v3.Filter, error) {
	return makeFilter("envoy.filters.network.sni_cluster", &envoy_sni_cluster_v3.SniCluster{})
}

func makeL4Destination(opts destinationOpts) (*pbmesh.L4Destination, error) {
	// TODO(proxystate): implement access logs at top level
	//accessLogs, err := accesslogs.MakeAccessLogs(opts.accessLogs, false)
	//if err != nil && opts.logger != nil {
	//	opts.logger.Warn("could not make access log xds for tcp proxy", err)
	//}

	l4Dest := &pbmesh.L4Destination{
		//AccessLog:        accessLogs,
		Name:       opts.cluster,
		StatPrefix: makeStatPrefix(opts.statPrefix, opts.filterName),
	}
	return l4Dest, nil
}

func makeConnectionLimitFilter(limit int) (*envoy_listener_v3.Filter, error) {
	cfg := &envoy_connection_limit_v3.ConnectionLimit{
		StatPrefix:     "inbound_connection_limit",
		MaxConnections: wrapperspb.UInt64(uint64(limit)),
	}
	return makeFilter("envoy.filters.network.connection_limit", cfg)
}

func makeStatPrefix(prefix, filterName string) string {
	// Replace colons here because Envoy does that in the metrics for the actual
	// clusters but doesn't in the stat prefix here while dashboards assume they
	// will match.
	return fmt.Sprintf("%s%s", prefix, strings.Replace(filterName, ":", "_", -1))
}

func makeTracingFromUserConfig(configJSON string) (*envoy_http_v3.HttpConnectionManager_Tracing, error) {
	// Type field is present so decode it as a anypb.Any
	var any anypb.Any
	if err := protojson.Unmarshal([]byte(configJSON), &any); err != nil {
		return nil, err
	}
	var t envoy_http_v3.HttpConnectionManager_Tracing
	if err := proto.Unmarshal(any.Value, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func (g *ResourceGenerator) makeL7Destination(opts destinationOpts) (*pbmesh.L7Destination, error) {
	dest := &pbmesh.L7Destination{}

	// TODO(proxystate) access logs will be added to proxystate top level and in xds generation
	//accessLogs, err := accesslogs.MakeAccessLogs(opts.accessLogs, false)
	//if err != nil && opts.logger != nil {
	//	opts.logger.Warn("could not make access log xds for http connection manager", err)
	//}

	// An L7 Destination's name will be the route name, so during xds generation the route can be looked up.
	dest.Name = opts.routeName
	dest.StatPrefix = makeStatPrefix(opts.statPrefix, opts.filterName)

	// TODO(proxystate) tracing will be added at the top level proxystate and xds generation
	//if opts.tracing != nil {
	//	cfg.Tracing = opts.tracing
	//}

	if opts.useRDS {
		if opts.cluster != "" {
			return nil, fmt.Errorf("cannot specify cluster name when using RDS")
		}
	} else {
		dest.StaticRoute = true

		if opts.cluster == "" {
			return nil, fmt.Errorf("must specify cluster name when not using RDS")
		}

		routeRule := &pbmesh.RouteRule{
			Match: &pbmesh.RouteMatch{
				PathMatch: &pbmesh.PathMatch{
					PathMatch: &pbmesh.PathMatch_Prefix{
						Prefix: "/",
					},
				},
				// TODO(banks) Envoy supports matching only valid GRPC
				// requests which might be nice to add here for gRPC services
				// but it's not supported in our current envoy SDK version
				// although docs say it was supported by 1.8.0. Going to defer
				// that until we've updated the deps.
			},
			Destination: &pbmesh.RouteDestination{
				Destination: &pbmesh.RouteDestination_Cluster{
					Cluster: &pbmesh.DestinationCluster{
						Name: opts.cluster,
					},
				},
			},
		}

		var timeoutCfg *pbmesh.TimeoutConfig
		r := routeRule.GetDestination()

		if opts.requestTimeoutMs != nil {
			if timeoutCfg == nil {
				timeoutCfg = &pbmesh.TimeoutConfig{}
			}
			timeoutCfg.Timeout = durationpb.New(time.Duration(*opts.requestTimeoutMs) * time.Millisecond)
		}

		if opts.idleTimeoutMs != nil {
			if timeoutCfg == nil {
				timeoutCfg = &pbmesh.TimeoutConfig{}
			}
			timeoutCfg.IdleTimeout = durationpb.New(time.Duration(*opts.idleTimeoutMs) * time.Millisecond)
		}
		r.DestinationConfiguration = &pbmesh.DestinationConfiguration{
			TimeoutConfig: timeoutCfg,
		}

		// If a path is provided, do not match on a catch-all prefix
		if opts.routePath != "" {
			routeRule.Match.PathMatch = &pbmesh.PathMatch{
				PathMatch: &pbmesh.PathMatch_Exact{
					Exact: opts.routePath,
				},
			}
		}

		// Create static route object
		route := &pbmesh.Route{
			Name: opts.routeName,
			VirtualHosts: []*pbmesh.VirtualHost{
				{
					Name:    opts.filterName,
					Domains: []string{"*"},
					RouteRules: []*pbmesh.RouteRule{
						routeRule,
					},
				},
			},
		}
		// Save the route to proxy state.
		g.proxyState.Routes[route.Name] = route
	}

	dest.Protocol = l7Protocols[opts.protocol]

	dest.IncludeXfcc = opts.forwardClientDetails
	// TODO(proxystate) need to include xfcc policy
	//dest.XfccPolicy = opts.forwardClientPolicy
	//// Note the default leads to setting HttpConnectionManager_SANITIZE
	//if opts.forwardClientDetails {
	//	cfg.ForwardClientCertDetails = opts.forwardClientPolicy
	//	cfg.SetCurrentClientCertDetails = &envoy_http_v3.HttpConnectionManager_SetCurrentClientCertDetails{
	//		Subject: &wrapperspb.BoolValue{Value: true},
	//		Cert:    true,
	//		Chain:   true,
	//		Dns:     true,
	//		Uri:     true,
	//	}
	//}

	// Like injectConnectFilters for L4, here we ensure that the first filter
	// (other than the "envoy.grpc_http1_bridge" filter) in the http filter
	// chain of a public listener is the authz filter to prevent unauthorized
	// access and that every filter chain uses our TLS certs.
	if len(opts.httpAuthzFilters) > 0 {
		// TODO(proxystate): support intentions
		dest.Intentions = make([]*pbmesh.L7Intention, 0)
		//cfg.HttpFilters = append(opts.httpAuthzFilters, cfg.HttpFilters...)
	}

	// TODO(proxystate): add grpc http filters in xds
	//if opts.protocol == "grpc" {
	//	grpcHttp1Bridge, err := makeEnvoyHTTPFilter(
	//		"envoy.filters.http.grpc_http1_bridge",
	//		&envoy_grpc_http1_bridge_v3.Config{},
	//	)
	//	if err != nil {
	//		return nil, err
	//	}
	//
	//	// In envoy 1.14.x the default value "stats_for_all_methods=true" was
	//	// deprecated, and was changed to "false" in 1.18.x. Avoid using the
	//	// default. TODO: we may want to expose this to users somehow easily.
	//	grpcStatsFilter, err := makeEnvoyHTTPFilter(
	//		"envoy.filters.http.grpc_stats",
	//		&envoy_grpc_stats_v3.FilterConfig{
	//			PerMethodStatSpecifier: &envoy_grpc_stats_v3.FilterConfig_StatsForAllMethods{
	//				StatsForAllMethods: makeBoolValue(true),
	//			},
	//		},
	//	)
	//	if err != nil {
	//		return nil, err
	//	}
	//
	//	// Add grpc bridge before router and authz, and the stats in front of that.
	//	cfg.HttpFilters = append([]*envoy_http_v3.HttpFilter{
	//		grpcStatsFilter,
	//		grpcHttp1Bridge,
	//	}, cfg.HttpFilters...)
	//}

	return dest, nil
}

func makeEnvoyListenerFilter(name string, cfg proto.Message) (*envoy_listener_v3.ListenerFilter, error) {
	any, err := anypb.New(cfg)
	if err != nil {
		return nil, err
	}
	return &envoy_listener_v3.ListenerFilter{
		Name:       name,
		ConfigType: &envoy_listener_v3.ListenerFilter_TypedConfig{TypedConfig: any},
	}, nil
}

func makeFilter(name string, cfg proto.Message) (*envoy_listener_v3.Filter, error) {
	any, err := anypb.New(cfg)
	if err != nil {
		return nil, err
	}

	return &envoy_listener_v3.Filter{
		Name:       name,
		ConfigType: &envoy_listener_v3.Filter_TypedConfig{TypedConfig: any},
	}, nil
}

func makeEnvoyHTTPFilter(name string, cfg proto.Message) (*envoy_http_v3.HttpFilter, error) {
	any, err := anypb.New(cfg)
	if err != nil {
		return nil, err
	}

	return &envoy_http_v3.HttpFilter{
		Name:       name,
		ConfigType: &envoy_http_v3.HttpFilter_TypedConfig{TypedConfig: any},
	}, nil
}

func makeCommonTLSContext(
	leaf *structs.IssuedCert,
	rootPEMs string,
	tlsParams *envoy_tls_v3.TlsParameters,
) *envoy_tls_v3.CommonTlsContext {
	if rootPEMs == "" {
		return nil
	}
	if tlsParams == nil {
		tlsParams = &envoy_tls_v3.TlsParameters{}
	}

	return &envoy_tls_v3.CommonTlsContext{
		TlsParams: tlsParams,
		TlsCertificates: []*envoy_tls_v3.TlsCertificate{
			{
				CertificateChain: &envoy_core_v3.DataSource{
					Specifier: &envoy_core_v3.DataSource_InlineString{
						InlineString: lib.EnsureTrailingNewline(leaf.CertPEM),
					},
				},
				PrivateKey: &envoy_core_v3.DataSource{
					Specifier: &envoy_core_v3.DataSource_InlineString{
						InlineString: lib.EnsureTrailingNewline(leaf.PrivateKeyPEM),
					},
				},
			},
		},
		ValidationContextType: &envoy_tls_v3.CommonTlsContext_ValidationContext{
			ValidationContext: &envoy_tls_v3.CertificateValidationContext{
				// TODO(banks): later for L7 support we may need to configure ALPN here.
				TrustedCa: &envoy_core_v3.DataSource{
					Specifier: &envoy_core_v3.DataSource_InlineString{
						InlineString: rootPEMs,
					},
				},
			},
		},
	}
}

func makeDownstreamTLSTransportSocket(tlsContext *envoy_tls_v3.DownstreamTlsContext) (*envoy_core_v3.TransportSocket, error) {
	if tlsContext == nil {
		return nil, nil
	}
	return makeTransportSocket("tls", tlsContext)
}

func makeUpstreamTLSTransportSocket(tlsContext *envoy_tls_v3.UpstreamTlsContext) (*envoy_core_v3.TransportSocket, error) {
	if tlsContext == nil {
		return nil, nil
	}
	return makeTransportSocket("tls", tlsContext)
}

func makeTransportSocket(name string, config proto.Message) (*envoy_core_v3.TransportSocket, error) {
	any, err := anypb.New(config)
	if err != nil {
		return nil, err
	}
	return &envoy_core_v3.TransportSocket{
		Name: name,
		ConfigType: &envoy_core_v3.TransportSocket_TypedConfig{
			TypedConfig: any,
		},
	}, nil
}

func makeCommonTLSContextFromFiles(caFile, certFile, keyFile string) *envoy_tls_v3.CommonTlsContext {
	ctx := envoy_tls_v3.CommonTlsContext{
		TlsParams: &envoy_tls_v3.TlsParameters{},
	}

	// Verify certificate of peer if caFile is specified
	if caFile != "" {
		ctx.ValidationContextType = &envoy_tls_v3.CommonTlsContext_ValidationContext{
			ValidationContext: &envoy_tls_v3.CertificateValidationContext{
				TrustedCa: &envoy_core_v3.DataSource{
					Specifier: &envoy_core_v3.DataSource_Filename{
						Filename: caFile,
					},
				},
			},
		}
	}

	// Present certificate for mTLS if cert and key files are specified
	if certFile != "" && keyFile != "" {
		ctx.TlsCertificates = []*envoy_tls_v3.TlsCertificate{
			{
				CertificateChain: &envoy_core_v3.DataSource{
					Specifier: &envoy_core_v3.DataSource_Filename{
						Filename: certFile,
					},
				},
				PrivateKey: &envoy_core_v3.DataSource{
					Specifier: &envoy_core_v3.DataSource_Filename{
						Filename: keyFile,
					},
				},
			},
		}
	}

	return &ctx
}

func validateListenerTLSConfig(tlsMinVersion types.TLSVersion, cipherSuites []types.TLSCipherSuite) error {
	// Validate. Configuring cipher suites is only applicable to connections negotiated
	// via TLS 1.2 or earlier. Other cases shouldn't be possible as we validate them at
	// input but be resilient to bugs later.
	if len(cipherSuites) != 0 {
		if _, ok := tlsVersionsWithConfigurableCipherSuites[tlsMinVersion]; !ok {
			return fmt.Errorf("configuring CipherSuites is only applicable to connections negotiated with TLS 1.2 or earlier, TLSMinVersion is set to %s in config", tlsMinVersion)
		}
	}

	return nil
}

var tlsVersionsWithConfigurableCipherSuites = map[types.TLSVersion]struct{}{
	// Remove these two if Envoy ever sets TLS 1.3 as default minimum
	types.TLSVersionUnspecified: {},
	types.TLSVersionAuto:        {},

	types.TLSv1_0: {},
	types.TLSv1_1: {},
	types.TLSv1_2: {},
}

func makeTLSParametersFromProxyTLSConfig(tlsConf *structs.MeshDirectionalTLSConfig) *pbmesh.TLSParameters {
	if tlsConf == nil {
		return &pbmesh.TLSParameters{}
	}

	return makeTLSParametersFromTLSConfig(tlsConf.TLSMinVersion, tlsConf.TLSMaxVersion, tlsConf.CipherSuites)
}

func makeTLSParametersFromTLSConfig(
	tlsMinVersion types.TLSVersion,
	tlsMaxVersion types.TLSVersion,
	cipherSuites []types.TLSCipherSuite,
) *pbmesh.TLSParameters {
	tlsParams := pbmesh.TLSParameters{}

	if tlsMinVersion != types.TLSVersionUnspecified {
		tlsParams.MinVersion = tlsVersions[tlsMinVersion]
	}
	if tlsMaxVersion != types.TLSVersionUnspecified {
		tlsParams.MaxVersion = tlsVersions[tlsMaxVersion]
	}
	if len(cipherSuites) != 0 {
		var suites []pbmesh.TLSCipherSuite
		for _, cs := range cipherSuites {
			suites = append(suites, tlsCipherSuites[cs])
		}
		tlsParams.CipherSuites = suites
	}

	return &tlsParams
}

var tlsVersions = map[types.TLSVersion]pbmesh.TLSVersion{
	types.TLSVersionAuto: pbmesh.TLSVersion_TLS_VERSION_AUTO,
	types.TLSv1_0:        pbmesh.TLSVersion_TLS_VERSION_1_0,
	types.TLSv1_1:        pbmesh.TLSVersion_TLS_VERSION_1_1,
	types.TLSv1_2:        pbmesh.TLSVersion_TLS_VERSION_1_2,
	types.TLSv1_3:        pbmesh.TLSVersion_TLS_VERSION_1_3,
}

var tlsCipherSuites = map[types.TLSCipherSuite]pbmesh.TLSCipherSuite{
	types.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256:       pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_ECDSA_AES128_GCM_SHA256,
	types.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256: pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_ECDSA_CHACHA20_POLY1305,
	types.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256:         pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_RSA_AES128_GCM_SHA256,
	types.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256:   pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_RSA_CHACHA20_POLY1305,
	types.TLS_ECDHE_ECDSA_WITH_AES_128_CBC_SHA:          pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_ECDSA_AES128_SHA,
	types.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA:            pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_RSA_AES128_SHA,
	types.TLS_RSA_WITH_AES_128_GCM_SHA256:               pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_AES128_GCM_SHA256,
	types.TLS_RSA_WITH_AES_128_CBC_SHA:                  pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_AES128_SHA,
	types.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384:       pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_ECDSA_AES256_GCM_SHA384,
	types.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384:         pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_RSA_AES256_GCM_SHA384,
	types.TLS_ECDHE_ECDSA_WITH_AES_256_CBC_SHA:          pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_ECDSA_AES256_SHA,
	types.TLS_ECDHE_RSA_WITH_AES_256_CBC_SHA:            pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_ECDHE_RSA_AES256_SHA,
	types.TLS_RSA_WITH_AES_256_GCM_SHA384:               pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_AES256_GCM_SHA384,
	types.TLS_RSA_WITH_AES_256_CBC_SHA:                  pbmesh.TLSCipherSuite_TLS_CIPHER_SUITE_AES256_SHA,
}

var l7Protocols = map[string]pbmesh.L7Protocol{
	"http":  pbmesh.L7Protocol_L7_PROTOCOL_HTTP,
	"http2": pbmesh.L7Protocol_L7_PROTOCOL_HTTP2,
	"grpc":  pbmesh.L7Protocol_L7_PROTOCOL_GRPC,
}

var balanceConnections = map[string]pbmesh.BalanceConnections{
	"":                             pbmesh.BalanceConnections_BALANCE_CONNECTIONS_DEFAULT,
	structs.ConnectionExactBalance: pbmesh.BalanceConnections_BALANCE_CONNECTIONS_EXACT,
}
