// +build consulent

// The gossip syncer is responsible for syncing the gossip network with the
// areas defined in the state store.
package consul

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/hashicorp/memberlist"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-memdb"
	"github.com/hashicorp/serf/serf"

	apool "github.com/hashicorp/consul/agent/consul/area"
	"github.com/hashicorp/consul/agent/metadata"
	"github.com/hashicorp/consul/agent/router"
	"github.com/hashicorp/consul/agent/structs"
	"github.com/hashicorp/consul/lib"
	libserf "github.com/hashicorp/consul/lib/serf"
	"github.com/hashicorp/consul/types"
)

// gossipSyncWait is a required backoff time if there's an error in the sync
// process
const gossipSyncWait = 30 * time.Second

// retryJoinArea is a potentially long-running goroutine that is responsible
// for trying to join to something in the retry join list for an area, if one
// is present. This will exit when the area's cluster is shut down, or if it
// can do one of the joins, or if there's a healthy server from the peer DC
// already (since flooding will keep things in sync on that end).
func (s *Server) retryJoinArea(areaID types.AreaID, cluster *serf.Serf, addresses []string) {
	ticker := time.NewTicker(s.config.SerfFloodInterval)
	defer ticker.Stop()
	defer s.logger.Debug("Retry join for area complete", "area", areaID)

	for {
		for _, member := range cluster.Members() {
			if ok, server := metadata.IsConsulServer(member); ok {
				if server.Datacenter != s.config.Datacenter {
					s.logger.Debug("Retry join for area found existing peer",
						"area", areaID,
						"peer", server.Name,
					)
					return
				}
			}
		}

		if n, _ := cluster.Join(addresses, true); n > 0 {
			s.logger.Debug("Retry join for area joined peers",
				"area", areaID,
				"num_peers", n,
			)
			return
		}

		select {
		case <-cluster.ShutdownCh():
			return

		case <-ticker.C:
			continue
		}
	}
}

// syncGossip is a long-running goroutine that is responsible for watching
// changes to the areas in the state store and applying them to this server's
// gossip network.
func (s *Server) syncGossip() {
	for {
		if err := s.syncGossipAreasAndBlock(); err != nil {
			s.logger.Warn("Gossip area sync error (will retry)", "error", err)
			select {
			case <-s.shutdownCh:
				return

			case <-time.After(gossipSyncWait):
				// Wait a while before we retry.
			}
		}

		select {
		case <-s.shutdownCh:
			return

		default:
		}
	}
}

// serfSnapshotPath returns the location of the given area's snapshot.
func (s *Server) serfSnapshotPath(areaID types.AreaID) string {
	return filepath.Join(s.config.DataDir, "serf", "area", string(areaID))
}

// gossipSerfConfig returns a base Serf configuration for a gossip network.
func (s *Server) gossipSerfConfig(areaID types.AreaID) (*serf.Config, chan serf.Event, error) {
	// Create a base configuration, similar to the WAN Serf.
	config := libserf.DefaultConfig()
	config.Init()
	config.EnableNameConflictResolution = false
	config.Logger = s.logger.StandardLogger(&hclog.StandardLoggerOptions{InferLevels: true})

	config.MemberlistConfig = memberlist.DefaultWANConfig()

	// Use settings from gossip_wan stanza of agent config for network areas
	config.MemberlistConfig.GossipNodes = s.config.SerfWANConfig.MemberlistConfig.GossipNodes
	config.MemberlistConfig.GossipInterval = s.config.SerfWANConfig.MemberlistConfig.GossipInterval
	config.MemberlistConfig.ProbeInterval = s.config.SerfWANConfig.MemberlistConfig.ProbeInterval
	config.MemberlistConfig.ProbeTimeout = s.config.SerfWANConfig.MemberlistConfig.ProbeTimeout
	config.MemberlistConfig.SuspicionMult = s.config.SerfWANConfig.MemberlistConfig.SuspicionMult
	config.MemberlistConfig.RetransmitMult = s.config.SerfWANConfig.MemberlistConfig.RetransmitMult

	config.MemberlistConfig.Logger = s.logger.StandardLogger(&hclog.StandardLoggerOptions{InferLevels: true})
	config.NodeName = fmt.Sprintf("%s.%s", s.config.NodeName, s.config.Datacenter)
	config.ProtocolVersion = protocolVersionMap[s.config.ProtocolVersion]
	config.ReconnectTimeout = 3 * 24 * time.Hour
	config.Tags["role"] = "consul"
	config.Tags["dc"] = s.config.Datacenter
	config.Tags["id"] = string(s.config.NodeID)
	config.Tags["vsn"] = fmt.Sprintf("%d", s.config.ProtocolVersion)
	config.Tags["vsn_min"] = fmt.Sprintf("%d", ProtocolVersionMin)
	config.Tags["vsn_max"] = fmt.Sprintf("%d", ProtocolVersionMax)
	config.Tags["build"] = s.config.Build

	if s.acls.ACLsEnabled() {
		// we need to start advertising whatever mode Consul is in right now
		// this is somewhat racey as before we finish setting up the network area
		// we might transition from legacy to new ACLs. To mitigate this we will
		// Check on the ACL mode after actually starting up the Serf instance
		// and update as necessary
		if s.UseLegacyACLs() {
			config.Tags["acls"] = string(structs.ACLModeLegacy)
		} else {
			config.Tags["acls"] = string(structs.ACLModeEnabled)
		}
	} else {
		config.Tags["acls"] = string(structs.ACLModeDisabled)
	}

	// feature flag: advertise support for federation states
	config.Tags["ft_fs"] = "1"

	// feature flag: advertise support for service-intentions
	config.Tags["ft_si"] = "1"

	// add all the enterprise serf tags
	addEnterpriseSerfTags(config.Tags, s.config.AgentEnterpriseMeta())

	if s.config.OverrideInitialSerfTags != nil {
		s.config.OverrideInitialSerfTags(config.Tags)
	}

	// Figure out the advertise address that ended up in the WAN Serf. This
	// is super jank but totally avoids adding even more address config, so
	// it can ride off the WAN configs for now.
	var wanIP net.IP
	for _, member := range s.serfWAN.Members() {
		if member.Name == config.NodeName {
			wanIP = member.Addr
			break
		}
	}
	if wanIP == nil {
		return nil, nil, fmt.Errorf("could not find WAN IP address")
	}
	config.MemberlistConfig.AdvertiseAddr = wanIP.String()

	// Advertise the RPC port, and also set it to the bind port, which is
	// what we will default to for joins when no port is supplied.
	addr := s.Listener.Addr().(*net.TCPAddr)
	config.Tags["port"] = fmt.Sprintf("%d", addr.Port)
	config.MemberlistConfig.BindPort = addr.Port
	config.MemberlistConfig.AdvertisePort = addr.Port

	// The ID is a GUID so that's a safe string to use to form the snapshot
	// path.
	if s.config.DevMode {
		config.SnapshotPath = ""
	} else {
		path := s.serfSnapshotPath(areaID)
		if err := lib.EnsurePath(path, false); err != nil {
			return nil, nil, fmt.Errorf("could not create snapshot path %q: %v", path, err)
		}
		config.SnapshotPath = path
	}

	// Create a new event channel.
	eventCh := make(chan serf.Event, 256)
	config.EventCh = eventCh

	return config, eventCh, nil
}

// rpcPort is used for the flood joiner. In this case we want to try to join to
// the advertised RPC port since that's where gossip goes.
func addrWithRPCPort(s *metadata.Server) (string, error) {
	port := 0
	if s.Port > 0 {
		port = s.Port
	} else {
		return "", fmt.Errorf("no rpc port for server %s", s.Addr.String())
	}
	addr, _, err := net.SplitHostPort(s.Addr.String())
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s:%d", addr, port), nil
}

// syncGossipAreasAndBlock syncs the current state store areas with the gossip
// network and then blocks for changes to the state store.
func (s *Server) syncGossipAreasAndBlock() error {
	// Pull the state store contents and set up to block for changes.
	state := s.fsm.State()
	ws := memdb.NewWatchSet()
	ws.Add(state.AbandonCh())
	ws.Add(s.shutdownCh)
	_, areas, err := state.AreaList(ws)
	if err != nil {
		return err
	}

	// Index all the areas to make it easier to find areas to delete.
	index := make(map[types.AreaID]struct{})
	for _, area := range areas {
		areaID := area.ID
		index[areaID] = struct{}{}
	}

	// Remove any areas that are no longer present in the state store.
	for _, areaID := range s.gossipNetwork.ListAreas() {
		if _, ok := index[areaID]; !ok {
			if cluster, ok := s.gossipNetwork.GetArea(areaID); ok {
				if err := cluster.Leave(); err != nil {
					s.logger.Warn("Could not leave area", "area", areaID, "error", err)
				}

				if err := s.gossipNetwork.RemoveArea(areaID); err != nil {
					return err
				}

				if err := s.router.RemoveArea(areaID); err != nil {
					return err
				}

				if !s.config.DevMode {
					path := s.serfSnapshotPath(areaID)
					if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
						s.logger.Warn("Could not remove snapshot for area",
							"snapshot", path,
							"area", areaID,
							"error", err,
						)
					}
				}

				s.logger.Debug("Removed area from gossip network", "area", areaID)
			}
		}
	}

	// Add any areas that are in the state store but not the gossip network,
	// or update existing areas.
	for _, area := range areas {
		areaID := area.ID
		if _, ok := s.gossipNetwork.GetArea(areaID); !ok {
			config, eventCh, err := s.gossipSerfConfig(areaID)
			if err != nil {
				return err
			}

			// Register the area with the gossip network, which will
			// plumb gossip messages directed to this area over the
			// RPC socket into the Serf instance.
			cluster, err := s.gossipNetwork.AddArea(s.logger, areaID, area.PeerDatacenter, config)
			if err != nil {
				return err
			}

			s.tlsConfigurator.UpdateAreaPeerDatacenterUseTLS(area.PeerDatacenter, area.UseTLS)

			// acls cannot be enabled while online so we just need to check if we transitioned from legacy
			// to new acls between creating the config and starting serf.
			if s.acls.ACLsEnabled() && !s.UseLegacyACLs() && config.Tags["acls"] == string(structs.ACLModeLegacy) {
				libserf.UpdateTag(cluster, "acls", string(structs.ACLModeEnabled))
			}

			// Register the area with the router, which will make it
			// available for RPC forwarding. We also arrange to plumb
			// Serf events into the router to keep the active servers
			// manager up to date.
			if err := s.router.AddArea(areaID, cluster, apool.NewRPCPing(s.gossipNetwork.Pool)); err != nil {
				return err
			}
			go router.HandleSerfEvents(s.logger, s.router, areaID,
				cluster.ShutdownCh(), eventCh)

			// Do a one-off join to any other LAN servers, and then
			// fire up a join goroutine for maintenance.
			router.FloodJoins(s.logger, addrWithRPCPort, s.config.Datacenter, s.serfLAN, cluster)
			go s.Flood(addrWithRPCPort, cluster)

			// Fire off a retry join routine if the user configured
			// some addresses.
			if len(area.RetryJoin) > 0 {
				addresses := area.RetryJoin
				go s.retryJoinArea(areaID, cluster, addresses)
			}

			s.logger.Debug("Added area to gossip network", "area", areaID)
		} else {
			s.tlsConfigurator.UpdateAreaPeerDatacenterUseTLS(area.PeerDatacenter, area.UseTLS)

			if err := s.router.UpdateArea(areaID, area); err != nil {
				return err
			}

			s.logger.Debug("Updated area in gossip network", "area", areaID)
		}
	}

	// Block for any changes to the state store.
	ws.Watch(nil)
	return nil
}
