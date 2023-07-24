//go:build consulent
// +build consulent

package event

import (
	"strings"

	"golang.org/x/exp/slices"
)

const (
	accessorId               = "AccessorID"
	acls                     = "ACLs"
	action                   = "Action"
	address                  = "Address"
	aliasNode                = "AliasNode"
	aliasService             = "AliasService"
	allowedRedirectURIs      = "AllowedRedirectURIs"
	allowedSTSHeaderValues   = "AllowedSTSHeaderValues"
	authMethod               = "AuthMethod"
	balanceInboundCxn        = "BalanceInboundConnections"
	balanceoutboundCxn       = "BalanceOutboundConnections"
	behavior                 = "Behavior"
	bindName                 = "BindName"
	bindNamespace            = "BindNamespace"
	bindType                 = "BindType"
	body                     = "Body"
	boundAudiences           = "BoundAudiences"
	boundIAMPrincipalARNs    = "BoundIAMPrincipalARNs"
	boundIssuer              = "BoundIssuer"
	caFile                   = "CAFile"
	certFile                 = "CertFile"
	check                    = "Check"
	checkID                  = "CheckID"
	checks                   = "Checks"
	choiceCount              = "ChoiceCount"
	cipherSuites             = "CipherSuites"
	cleanupDS                = "CleanupDeadServers"
	clientCertURI            = "ClientCertURI"
	clockSkewLeeway          = "ClockSkewLeeway"
	clusterName              = "ClusterName"
	connect                  = "Connect"
	connectTimeout           = "ConnectTimeout"
	connectTimeoutMs         = "ConnectTimeoutMs"
	consulNamespaceOverrides = "ConsulNamespaceOverrides"
	consulNamespacePrefix    = "ConsulNamespacePrefix"
	coord                    = "Coord"
	createdAt                = "CreatedAt"
	createIndex              = "CreateIndex"
	createTime               = "CreateTime"
	datacenter               = "Datacenter"
	datacenters              = "Datacenters"
	defaults                 = "Defaults"
	defaultSubset            = "DefaultSubset"
	deregisterCSA            = "DeregisterCriticalServiceAfter"
	description              = "Description"
	destination              = "Destination"
	destinationName          = "DestinationName"
	destinationNS            = "DestinationNS"
	dialedDirectly           = "DialedDirectly"
	disableListenerLogs      = "DisableListenerLogs"
	disableRedirects         = "DisableRedirects"
	disableUpgradeM          = "DisableUpgradeMigration"
	displayName              = "DisplayName"
	dns                      = "DNS"
	dockerContainerID        = "DockerContainerID"
	enabled                  = "Enabled"
	enableIAMEntityDetails   = "EnableIAMEntityDetails"
	enableTagOverride        = "EnableTagOverride"
	enforcingConsecutive5xx  = "EnforcingConsecutive5xx"
	enforcingConsecutive5xx_ = "enforcing_consecutive_5xx"
	expirationLeeway         = "ExpirationLeeway"
	expirationTime           = "ExpirationTime"
	expirationTTL            = "ExpirationTTL"
	expose                   = "Expose"
	externalSNI              = "ExternalSNI"
	failover                 = "Failover"
	failuresBeforeC          = "FailuresBeforeCritical"
	failuresBeforeW          = "FailuresBeforeWarning"
	field                    = "Field"
	fieldValue               = "FieldValue"
	filter                   = "Filter"
	forceWithoutCrossS       = "ForceWithoutCrossSigning"
	grpc                     = "GRPC"
	grpcUseTLS               = "GRPCUseTLS"
	h2PING                   = "H2PING"
	h2PingUseTLS             = "H2PingUseTLS"
	header                   = "Header"
	host                     = "Host"
	hostname                 = "Hostname"
	hostnames                = "Hostnames"
	hosts                    = "Hosts"
	http                     = "HTTP"
	iamEndpoint              = "IAMEndpoint"
	iamEntityTags            = "IAMEntityTags"
	id                       = "ID"
	idleTimeout              = "IdleTimeout"
	interval                 = "Interval"
	invert                   = "Invert"
	jsonFormat               = "JSONFormat"
	jwksURL                  = "JWKSURL"
	jwtSupportedAlgs         = "JWTSupportedAlgs"
	jwtValidationPubKeys     = "JWTValidationPubKeys"
	keyFile                  = "KeyFile"
	kind                     = "Kind"
	lastContactThreshold     = "LastContactThreshold"
	legacyCreateTime         = "LegacyCreateTime"
	legacyID                 = "LegacyID"
	legacyUpdateTime         = "LegacyUpdateTime"
	listenerPort             = "ListenerPort"
	loadBalancer             = "LoadBalancer"
	local                    = "Local"
	localConnectTMs          = "LocalConnectTimeoutMs"
	localPathPort            = "LocalPathPort"
	localRequestTMs          = "LocalRequestTimeoutMs"
	lockDelay                = "LockDelay"
	mapNamespaces            = "MapNamespaces"
	maxConcurrentRequests    = "MaxConcurrentRequests"
	maxConnections           = "MaxConnections"
	maxFailures              = "maxFailures"
	maxFailures_             = "max_failures"
	maximumRingSize          = "MaximumRingSize"
	maxInboundCxn            = "MaxInboundConnections"
	maxPendingRequests       = "MaxPendingRequests"
	maxRetries               = "MaxRetries"
	maxTokenTTL              = "MaxTokenTTL"
	maxTrailingLogs          = "MaxTrailingLogs"
	maxVersion               = "MaxVersion"
	meshDestinationsOnly     = "MeshDestinationsOnly"
	meshGateway              = "MeshGateway"
	method                   = "Method"
	methods                  = "Methods"
	minimumRingSize          = "MinimumRingSize"
	minQuorum                = "MinQuorum"
	minVersion               = "MinVersion"
	mode                     = "Mode"
	modifyIndex              = "ModifyIndex"
	name                     = "Name"
	namespace                = "Namespace"
	namespaceRules           = "NamespaceRules"
	node                     = "Node"
	nodeChecks               = "NodeChecks"
	nodeName                 = "NodeName"
	notBeforeLeeway          = "NotBeforeLeeway"
	notes                    = "Notes"
	numRetries               = "NumRetries"
	oidcCACRValues           = "OIDCCACRValues"
	oidcClientID             = "OIDCClientID"
	oidcDiscoveryURL         = "OIDCDiscoveryURL "
	oidcScopes               = "OIDCScopes"
	onlyPassing              = "OnlyPassing"
	oSService                = "OSService"
	outboundListenerPort     = "OutboundListenerPort"
	output                   = "Output"
	outputMaxSize            = "OutputMaxSize"
	overrideConnectTO        = "OverrideConnectTimeout"
	overrideMeshGateway      = "OverrideMeshGateway"
	overrideProtocol         = "OverrideProtocol"
	partition                = "Partition"
	path                     = "Path"
	pathExact                = "PathExact"
	pathPrefix               = "PathPrefix"
	pathRegex                = "PathRegex"
	peer                     = "Peer"
	peerDatacenter           = "PeerDatacenter"
	peering                  = "Peering"
	peerName                 = "PeerName"
	peerThroughMeshGateways  = "PeerThroughMeshGateways"
	policies                 = "Policies"
	policy                   = "Policy"
	port                     = "Port"
	precedence               = "Precedence"
	prefixRewrite            = "PrefixRewrite"
	present                  = "Present"
	protocol                 = "Protocol"
	provider                 = "Provider"
	proxy                    = "Proxy"
	redirect                 = "Redirect"
	redirectURI              = "RedirectURI"
	redundancyZoneTag        = "RedundancyZoneTag"
	remove                   = "Remove"
	requestTimeout           = "RequestTimeout"
	required                 = "Required"
	retryJoin                = "RetryJoin"
	retryOn                  = "RetryOn"
	retryOnConnectFailure    = "RetryOnConnectFailure"
	retryOnStatusCodes       = "RetryOnStatusCodes"
	roles                    = "Roles"
	rules                    = "Rules"
	sanitizeXForwardedCC     = "SanitizeXForwardedClientCert"
	sectionName              = "SectionName"
	segment                  = "Segment"
	selector                 = "Selector"
	serverExternalAddr       = "ServerExternalAddresses"
	serverStabilizationT     = "ServerStabilizationTime"
	service                  = "Service"
	serviceChecks            = "ServiceChecks"
	serviceID                = "ServiceID"
	serviceName              = "ServiceName"
	serviceSubset            = "ServiceSubset"
	session                  = "Session"
	set                      = "Set"
	skipNodeUpdate           = "SkipNodeUpdate"
	sni                      = "SNI"
	sourceIP                 = "SourceIP"
	sourceName               = "SourceName"
	sourceNS                 = "SourceNS"
	sources                  = "Sources"
	sourceType               = "SourceType"
	status                   = "Status"
	sTSEndpoint              = "STSEndpoint"
	subsets                  = "Subsets"
	successBeforePassing     = "SuccessBeforePassing"
	taggedAddresses          = "TaggedAddresses"
	tags                     = "Tags"
	target                   = "Target"
	tcp                      = "TCP"
	terminal                 = "Terminal"
	textFormat               = "TextFormat"
	timeout                  = "Timeout"
	tls                      = "TLS"
	tlsMaxVersion            = "TLSMaxVersion"
	tlsMinVersion            = "TLSMinVersion"
	tlsServerName            = "TLSServerName"
	tlsSkipVerify            = "TLSSkipVerify"
	tokenLocality            = "TokenLocality"
	transparentProxy         = "TransparentProxy"
	ttl                      = "TTL"
	typeString               = "Type"
	udp                      = "UDP"
	updatedAt                = "UpdatedAt"
	upgradeVersionTag        = "UpgradeVersionTag"
	upstreamConfig           = "UpstreamConfig"
	useTLS                   = "UseTLS"
	verboseOIDCLogging       = "VerboseOIDCLogging"
	weight                   = "Weight"
	weights                  = "Weights"
)

var (
	// endpoints to ignore when logging body of requests
	EndpointsToIgnore = []string{"/v1/kv", "/v1/snapshot"}

	GlobalAllowFields = []string{namespace, partition, datacenter, datacenters, peer, peerName}

	//allow-list of fields that do not need to be hmac-hashed for audit
	//
	// NOTE: We only specify end level fields at the moment. So nested keys need to be explicitly allow-listed.
	// Do not specify a field as part of this list if you are not sure if sensitive or not.
	//
	// We still log the request body of endpoints not specified as part of this list. The data is just hmac hashed.
	UnredactedEndpointFields = map[string][]string{
		// acl endpoints: covers /oidc/callback, /login, /logout and /oidc/auth-url
		"/v1/acl": {authMethod, redirectURI},
		// token endpoints generic fields: covers /token/:accessorID and /token/:accessorID/clone
		"/v1/acl/token": {
			accessorId, createIndex, createTime, description, local, id, name, serviceName,
			nodeName, modifyIndex, roles, expirationTime, expirationTTL, authMethod,
		},
		"/v1/acl/policy": {id, name, description, rules},
		"/v1/acl/role":   {id, name, description, serviceName, nodeName},
		"/v1/acl/auth-method": {
			name, typeString, description, displayName, maxTokenTTL, tokenLocality, namespaceRules, oidcDiscoveryURL,
			selector, bindNamespace, host, mapNamespaces, consulNamespacePrefix, consulNamespaceOverrides, jwksURL,
			iamEndpoint, maxRetries, boundIAMPrincipalARNs, jwtSupportedAlgs, boundAudiences, boundIssuer, expirationLeeway,
			notBeforeLeeway, clockSkewLeeway, jwtValidationPubKeys, oidcClientID, allowedRedirectURIs, oidcScopes,
			oidcCACRValues, verboseOIDCLogging, enableIAMEntityDetails, iamEntityTags, sTSEndpoint, allowedSTSHeaderValues,
		},
		"/v1/acl/binding-rule": {id, description, authMethod, selector, bindType, bindName},

		"/v1/partition": {name, description},

		"/v1/agent/check": {
			name, id, interval, notes, deregisterCSA, aliasNode, aliasService, dockerContainerID,
			grpc, grpcUseTLS, h2PING, h2PingUseTLS, http, method, body, disableRedirects,
			header, timeout, outputMaxSize, output, tlsServerName, tlsSkipVerify, tcp, udp,
			oSService, ttl, serviceID, status, successBeforePassing, failuresBeforeW, failuresBeforeC,
		},
		"v1/agent/connect/authorize": {target, clientCertURI},
		"/v1/agent/service/register": {
			name, id, tags, address, taggedAddresses, port, kind, proxy, connect, check,
			checks, enableTagOverride, weights,
		},

		// catalog endpoints: /register and /deregister
		"/v1/catalog": {
			id, node, address, taggedAddresses, service,
			check, skipNodeUpdate, checkID, serviceID,
		},

		// peering endpoints: /token and /establish
		"/v1/peering": {serverExternalAddr},

		// all config entries: ignored fields with potential sensitives data
		"/v1/config": {
			kind, name,
			enabled, tlsMinVersion, tlsMaxVersion, cipherSuites, clusterName,
			maxConnections, maxPendingRequests, maxConcurrentRequests, interval,
			maxFailures_, enforcingConsecutive5xx_, port, protocol, hosts, remove,
			meshDestinationsOnly, sanitizeXForwardedCC, peerThroughMeshGateways,
			required, mode, outboundListenerPort, dialedDirectly, checks, path,
			localPathPort, listenerPort, disableListenerLogs, typeString,
			jsonFormat, textFormat, connectTimeoutMs, balanceInboundCxn, balanceoutboundCxn,
			enforcingConsecutive5xx, maxFailures, localConnectTMs, localRequestTMs, externalSNI,
			action, pathExact, pathPrefix, pathRegex, methods, present, invert, precedence,
			description, legacyID, legacyCreateTime, legacyUpdateTime,
			service, connectTimeout, requestTimeout, filter, onlyPassing, defaultSubset,
			serviceSubset, policy, choiceCount, minimumRingSize, maximumRingSize,
			field, fieldValue, session, ttl, sourceIP, terminal, prefixRewrite, idleTimeout,
			numRetries, retryOnConnectFailure, retryOn, retryOnStatusCodes, weight,
			caFile, certFile, keyFile, address, sectionName, method, minVersion,
			maxVersion, hostname, hostnames, sni,
		},

		"/v1/connect/ca/configuration": {provider, forceWithoutCrossS},
		"/v1/connect/intentions": {
			description, sourceType, action, sourceName, sourceNS, destinationName, destinationNS,
			sourceType, updatedAt, createIndex, createdAt, modifyIndex, precedence,
		},
		"/v1/coordinate/update": {node, segment, coord},
		"/v1/discovery-chain":   {overrideConnectTO, overrideProtocol, overrideMeshGateway},

		"/v1/operator/area": {peerDatacenter, retryJoin, useTLS},
		"/v1/operator/autopilot/configuration": {
			cleanupDS, lastContactThreshold, maxTrailingLogs, minQuorum, serverStabilizationT,
			redundancyZoneTag, disableUpgradeM, upgradeVersionTag,
		},

		"/v1/namespace":      {name, description, acls},
		"/v1/query":          {name, session, service, tags, connect, dns},
		"/v1/session/create": {lockDelay, node, name, checks, nodeChecks, serviceChecks, behavior, ttl},
		"/v1/txn":            {node, service},
	}
	// methods whose request bodies will be audited
	allowedMethods = []string{"POST", "PUT"}
)

func isDenyListed(endpoint string) bool {
	for _, val := range EndpointsToIgnore {
		if strings.Contains(endpoint, val) {
			return true
		}
	}
	return false
}

func ShouldAuditRequestBody(endpoint string, method string) bool {
	if !slices.Contains(allowedMethods, method) {
		return false
	}
	if endpoint == "" {
		return true
	}
	//audit request body by default
	return !isDenyListed(endpoint)
}

// isUnredactedField tries to match by exact endpoint first then attempts to match
// on substring.
//
// Example 1. if a request is made to the `/v1/acl/login` endpoint, and our allowlist contains
// both `/v1/acl` and `v1/acl/login`, then isUnredactedField will use `v1/acl/login` fields
// to determine if the field being passed is unredacted.
//
// Example 2. if a request is made to the `/v1/acl/logout` endpoint and our allowlist only contains
// `/v1/acl` and `v1/acl/login`, then isUnredactedField will use `v1/acl` fields to determine
// if the field provided as a param should be unredacted.
func isUnredactedField(field string, endpoint string) bool {
	if slices.Contains(GlobalAllowFields, field) {
		return true
	}
	v := UnredactedEndpointFields[endpoint]
	if v == nil {
		for k, val := range UnredactedEndpointFields {
			if strings.Contains(endpoint, k) {
				v = val
			}
		}
	}

	return v != nil && slices.Contains(v, field)
}
