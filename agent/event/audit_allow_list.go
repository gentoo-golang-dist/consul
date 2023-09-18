//go:build consulent
// +build consulent

package event

import (
	"strings"

	"golang.org/x/exp/slices"
)

const (
	access                   = "Access"
	accessorId               = "AccessorID"
	action                   = "Action"
	active                   = "Active"
	addr                     = "address"
	address                  = "Address"
	adjustment               = "Adjustment"
	aliasNode                = "AliasNode"
	aliasService             = "AliasService"
	aliasServiceU            = "alias_service"
	allowedRedirectURIs      = "AllowedRedirectURIs"
	allowedSTSHeaderValues   = "AllowedSTSHeaderValues"
	audiences                = "Audiences"
	authMethod               = "AuthMethod"
	balanceInboundCxn        = "BalanceInboundConnections"
	balanceoutboundCxn       = "BalanceOutboundConnections"
	baseInterval             = "BaseInterval"
	behavior                 = "Behavior"
	bindAddressU             = "bind_address"
	bindName                 = "BindName"
	bindNamespace            = "BindNamespace"
	bindPortU                = "bind_port"
	bindType                 = "BindType"
	body                     = "Body"
	boundAudiences           = "BoundAudiences"
	boundIAMPrincipalARNs    = "BoundIAMPrincipalARNs"
	boundIssuer              = "BoundIssuer"
	cacheDuration            = "CacheDuration"
	caFile                   = "CAFile"
	caPath                   = "CAPath"
	certFile                 = "CertFile"
	check                    = "Check"
	checkID                  = "CheckID"
	checks                   = "Checks"
	choiceCount              = "ChoiceCount"
	cipherSuites             = "CipherSuites"
	cleanupDS                = "CleanupDeadServers"
	clientCertURI            = "ClientCertURI"
	clockSkewLeeway          = "ClockSkewLeeway"
	clockSkewSeconds         = "ClockSkewSeconds"
	clusterName              = "ClusterName"
	connect                  = "Connect"
	connectTimeout           = "ConnectTimeout"
	connectTimeoutMs         = "ConnectTimeoutMs"
	consulNamespaceOverrides = "ConsulNamespaceOverrides"
	consulNamespacePrefix    = "ConsulNamespacePrefix"
	createdAt                = "CreatedAt"
	createIndex              = "CreateIndex"
	createTime               = "CreateTime"
	csrMaxConcurrent         = "CSRMaxConcurrent"
	csrMaxPerSecond          = "CSRMaxPerSecond"
	datacenter               = "Datacenter"
	datacenters              = "Datacenters"
	defaultSubset            = "DefaultSubset"
	deregisterCSA            = "DeregisterCriticalServiceAfter"
	description              = "Description"
	destinationName          = "DestinationName"
	destinationNameU         = "destination_name"
	destinationNS            = "DestinationNS"
	destinationPartitionU    = "destination_partition"
	destinationServiceIdU    = "destination_service_id"
	destinationServiceNameU  = "destination_service_name"
	destinationTypeU         = "destination_type"
	destisnationNameU        = "destination_name"
	dialedDirectly           = "DialedDirectly"
	disableListenerLogs      = "DisableListenerLogs"
	disableRedirects         = "DisableRedirects"
	disableUpgradeM          = "DisableUpgradeMigration"
	displayName              = "DisplayName"
	dockerContainerID        = "DockerContainerID"
	enabled                  = "Enabled"
	enableIAMEntityDetails   = "EnableIAMEntityDetails"
	enableTagOverride        = "EnableTagOverride"
	enforcingConsecutive5xx  = "EnforcingConsecutive5xx"
	enforcingConsecutive5xxU = "enforcing_consecutive_5xx"
	errorString              = "Error"
	expirationLeeway         = "ExpirationLeeway"
	expirationTime           = "ExpirationTime"
	expirationTTL            = "ExpirationTTL"
	externalSNI              = "ExternalSNI"
	failuresBeforeC          = "FailuresBeforeCritical"
	failuresBeforeW          = "FailuresBeforeWarning"
	fetchAsynchronously      = "FetchAsynchronously"
	field                    = "Field"
	fieldValue               = "FieldValue"
	filter                   = "Filter"
	flags                    = "Flags"
	forceWithoutCrossS       = "ForceWithoutCrossSigning"
	forward                  = "Forward"
	grpc                     = "GRPC"
	grpcUseTLS               = "GRPCUseTLS"
	h2PING                   = "H2PING"
	h2PingUseTLS             = "H2PingUseTLS"
	hashString               = "Hash"
	header                   = "Header"
	headerName               = "HeaderName"
	height                   = "Height"
	host                     = "Host"
	hostname                 = "Hostname"
	hostnames                = "Hostnames"
	hosts                    = "Hosts"
	http                     = "HTTP"
	iamEndpoint              = "IAMEndpoint"
	iamEntityTags            = "IAMEntityTags"
	id                       = "ID"
	idleTimeout              = "IdleTimeout"
	ignoreCheckIDs           = "IgnoreCheckIDs"
	index                    = "Index"
	intermediateCertTTL      = "IntermediateCertTTL"
	intermediatePKINamespace = "IntermediatePKINamespace"
	intermediatePKIPath      = "IntermediatePKIPath"
	interval                 = "Interval"
	invert                   = "Invert"
	issuer                   = "Issuer"
	jsonFormat               = "JSONFormat"
	jwksURL                  = "JWKSURL"
	jwtSupportedAlgs         = "JWTSupportedAlgs"
	jwtValidationPubKeys     = "JWTValidationPubKeys"
	keyFile                  = "KeyFile"
	keyString                = "Key"
	kind                     = "Kind"
	lan                      = "lan"
	lastContactThreshold     = "LastContactThreshold"
	leafCertTTL              = "LeafCertTTL"
	legacyCreateTime         = "LegacyCreateTime"
	legacyID                 = "LegacyID"
	legacyUpdateTime         = "LegacyUpdateTime"
	listenerPort             = "ListenerPort"
	local                    = "Local"
	localBindAddressU        = "local_bind_address"
	localBindPortU           = "local_bind_port"
	localBindSocketModeU     = "local_bind_socket_mode"
	localBindSocketPathU     = "local_bind_socket_path"
	localConnectTMs          = "LocalConnectTimeoutMs"
	localPathPort            = "LocalPathPort"
	localRequestTMs          = "LocalRequestTimeoutMs"
	localServiceAddressU     = "local_service_address"
	localServicePortU        = "local_service_port"
	localServiceSocketPathU  = "local_service_socket_path"
	lockDelay                = "LockDelay"
	mapNamespaces            = "MapNamespaces"
	maxConcurrentRequests    = "MaxConcurrentRequests"
	maxConnections           = "MaxConnections"
	maxFailures              = "maxFailures"
	maxFailuresU             = "max_failures"
	maximumRingSize          = "MaximumRingSize"
	maxInboundCxn            = "MaxInboundConnections"
	maxInterval              = "MaxInterval"
	maxPendingRequests       = "MaxPendingRequests"
	maxRetries               = "MaxRetries"
	maxTokenTTL              = "MaxTokenTTL"
	maxTrailingLogs          = "MaxTrailingLogs"
	maxVersion               = "MaxVersion"
	meshDestinationsOnly     = "MeshDestinationsOnly"
	method                   = "Method"
	methods                  = "Methods"
	minimumRingSize          = "MinimumRingSize"
	minQuorum                = "MinQuorum"
	minVersion               = "MinVersion"
	mode                     = "Mode"
	modifyIndex              = "ModifyIndex"
	mountPath                = "MountPath"
	name                     = "Name"
	namespace                = "Namespace"
	namespaceRules           = "NamespaceRules"
	native                   = "Native"
	near                     = "Near"
	nearestN                 = "NearestN"
	node                     = "Node"
	nodeChecks               = "NodeChecks"
	nodeName                 = "NodeName"
	notAfter                 = "NotAfter"
	notBefore                = "NotBefore"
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
	overrideProtocol         = "OverrideProtocol"
	padForwardPayloadHeader  = "PadForwardPayloadHeader"
	partition                = "Partition"
	passing                  = "Passing"
	path                     = "Path"
	pathExact                = "PathExact"
	pathPrefix               = "PathPrefix"
	pathRegex                = "PathRegex"
	peer                     = "Peer"
	peerDatacenter           = "PeerDatacenter"
	peerName                 = "PeerName"
	peerThroughMeshGateways  = "PeerThroughMeshGateways"
	policy                   = "Policy"
	port                     = "Port"
	portU                    = "port"
	post                     = "POST"
	precedence               = "Precedence"
	prefixRewrite            = "PrefixRewrite"
	present                  = "Present"
	privateKeyType           = "PrivateKeyType"
	protocol                 = "Protocol"
	provider                 = "Provider"
	put                      = "PUT"
	redirectURI              = "RedirectURI"
	redundancyZoneTag        = "RedundancyZoneTag"
	regexp                   = "Regexp"
	remove                   = "Remove"
	removeEmptyTags          = "RemoveEmptyTags"
	requestTimeout           = "RequestTimeout"
	requestTimeoutMs         = "RequestTimeoutMs"
	required                 = "Required"
	resource                 = "Resource"
	retryJoin                = "RetryJoin"
	retryOn                  = "RetryOn"
	retryOnConnectFailure    = "RetryOnConnectFailure"
	retryOnStatusCodes       = "RetryOnStatusCodes"
	roles                    = "Roles"
	rootCertTTL              = "RootCertTTL"
	rootPKINamespace         = "RootPKINamespace"
	rootPKIPath              = "RootPKIPath"
	rules                    = "Rules"
	samenessGroup            = "SamenessGroup"
	sanitizeXForwardedCC     = "SanitizeXForwardedClientCert"
	sectionName              = "SectionName"
	segment                  = "Segment"
	selector                 = "Selector"
	serialNumber             = "SerialNumber"
	serverExternalAddr       = "ServerExternalAddresses"
	serverStabilizationT     = "ServerStabilizationTime"
	service                  = "Service"
	serviceID                = "ServiceID"
	serviceName              = "ServiceName"
	serviceSubset            = "ServiceSubset"
	session                  = "Session"
	size                     = "Size"
	skipNodeUpdate           = "SkipNodeUpdate"
	sni                      = "SNI"
	sourceIP                 = "SourceIP"
	sourceName               = "SourceName"
	sourceNS                 = "SourceNS"
	sourceType               = "SourceType"
	status                   = "Status"
	sTSEndpoint              = "STSEndpoint"
	successBeforePassing     = "SuccessBeforePassing"
	tags                     = "Tags"
	target                   = "Target"
	tcp                      = "TCP"
	terminal                 = "Terminal"
	textFormat               = "TextFormat"
	timeout                  = "Timeout"
	tlsMaxVersion            = "TLSMaxVersion"
	tlsMinVersion            = "TLSMinVersion"
	tlsServerName            = "TLSServerName"
	tlsSkipVerify            = "TLSSkipVerify"
	tokenLocality            = "TokenLocality"
	ttl                      = "TTL"
	typeString               = "Type"
	udp                      = "UDP"
	updatedAt                = "UpdatedAt"
	upgradeVersionTag        = "UpgradeVersionTag"
	uri                      = "URI"
	useTLS                   = "UseTLS"
	vec                      = "Vec"
	verb                     = "Verb"
	verboseOIDCLogging       = "VerboseOIDCLogging"
	wan                      = "wan"
	warning                  = "Warning"
	weight                   = "Weight"
	weights                  = "Weights"
)

var (
	// endpoints to ignore when logging body of requests
	EndpointsToIgnore = []string{"/v1/kv", "/v1/snapshot"}

	// list of fields globally allowed regardless of the endpoint
	GlobalAllowFields = []string{
		namespace, partition, datacenter, datacenters, peer, peerName, createIndex, modifyIndex,
		destinationPartitionU, destinationServiceNameU, destinationServiceIdU,
	}

	// shared allowlists
	catalogAllowlist = []string{
		id, name, node, address, addr, lan, wan, service, port,
		portU, tags, skipNodeUpdate, checkID, serviceID,
		notes, status, tcp, interval, deregisterCSA,
	}

	//allow-list of fields that do not need to be hmac-hashed for audit
	//
	// NOTE: We only specify end level fields at the moment. So nested keys need to be explicitly allow-listed.
	// Do not specify a field as part of this list if you are not sure if sensitive or not.
	//
	// We still log the request body of endpoints not specified as part of this list. The data is just hmac hashed.
	UnredactedEndpointFields = map[string][]string{
		// acl endpoints: covers /oidc/callback, /login, /logout and /oidc/auth-url
		"/v1/acl":                    {authMethod, redirectURI},
		"/v1/internal/acl/authorize": {resource, segment, access},
		// token endpoints generic fields: covers /token/:accessorID and /token/:accessorID/clone
		"/v1/acl/token": {
			accessorId, createTime, description, local, id, name, serviceName,
			nodeName, roles, expirationTime, expirationTTL, authMethod,
		},
		"/v1/acl/policy": {id, name, description, rules, hashString},
		"/v1/acl/role":   {id, name, description, serviceName, nodeName, hashString},
		"/v1/acl/auth-method": {
			name, typeString, description, displayName, maxTokenTTL, tokenLocality, namespaceRules, oidcDiscoveryURL,
			selector, bindNamespace, host, mapNamespaces, consulNamespacePrefix, consulNamespaceOverrides, jwksURL,
			iamEndpoint, maxRetries, boundIAMPrincipalARNs, jwtSupportedAlgs, boundAudiences, boundIssuer, expirationLeeway,
			notBeforeLeeway, clockSkewLeeway, jwtValidationPubKeys, oidcClientID, allowedRedirectURIs, oidcScopes,
			oidcCACRValues, verboseOIDCLogging, enableIAMEntityDetails, iamEntityTags, sTSEndpoint, allowedSTSHeaderValues,
		},
		"/v1/acl/binding-rule": {id, description, authMethod, selector, bindType, bindName},

		"/v1/partition": {name, description},

		// agent check endpoints: /register, /pass, /fail, /warn, /deregister and /update
		"/v1/agent/check": {
			name, id, interval, notes, deregisterCSA, aliasNode, aliasService, dockerContainerID,
			grpc, grpcUseTLS, h2PING, h2PingUseTLS, http, method, body, disableRedirects,
			header, timeout, outputMaxSize, output, tlsServerName, tlsSkipVerify, tcp, udp,
			oSService, ttl, serviceID, status, successBeforePassing, failuresBeforeW, failuresBeforeC,
		},
		"v1/agent/connect/authorize": {target, clientCertURI},
		"/v1/agent/service/register": {
			name, id, tags, address, addr, port, portU, kind, mode, connect, check, port,
			checks, enableTagOverride, weights, enabled, checkID, passing, warning, native,
			interval, notes, deregisterCSA, aliasNode, aliasService, dockerContainerID,
			grpc, grpcUseTLS, h2PING, h2PingUseTLS, http, method, body, disableRedirects,
			header, timeout, outputMaxSize, output, tlsServerName, tlsSkipVerify, tcp, udp,
			oSService, ttl, serviceID, status, successBeforePassing, failuresBeforeW, failuresBeforeC,
		},

		// peering endpoints: /token and /establish
		"/v1/peering": {serverExternalAddr},

		// all config entries: ignored fields with potential sensitives data
		"/v1/config": {
			kind, name, enabled, tlsMinVersion, tlsMaxVersion, cipherSuites, clusterName,
			maxConnections, maxPendingRequests, maxConcurrentRequests, interval,
			maxFailuresU, enforcingConsecutive5xxU, port, protocol, hosts, remove,
			meshDestinationsOnly, sanitizeXForwardedCC, peerThroughMeshGateways,
			required, mode, outboundListenerPort, dialedDirectly, checks, path,
			localPathPort, listenerPort, disableListenerLogs, typeString,
			jsonFormat, textFormat, connectTimeoutMs, balanceInboundCxn, balanceoutboundCxn,
			enforcingConsecutive5xx, maxFailures, localConnectTMs, localRequestTMs, externalSNI,
			action, pathExact, pathPrefix, pathRegex, methods, present, invert, precedence,
			description, legacyID, legacyCreateTime, legacyUpdateTime, service, connectTimeout,
			requestTimeout, filter, onlyPassing, defaultSubset, serviceSubset, policy, choiceCount,
			minimumRingSize, maximumRingSize, field, fieldValue, session, ttl, sourceIP, terminal,
			prefixRewrite, idleTimeout, numRetries, retryOnConnectFailure, retryOn, retryOnStatusCodes,
			weight, caFile, certFile, keyFile, address, sectionName, method, minVersion,
			maxVersion, hostname, hostnames, sni, issuer, uri, requestTimeoutMs,
			cacheDuration, fetchAsynchronously, baseInterval, maxInterval, audiences,
			headerName, padForwardPayloadHeader, size, clockSkewSeconds, forward,
			maxInboundCxn,
		},

		"/v1/connect/ca/configuration": {
			provider, forceWithoutCrossS, id, name, active, notBefore, notAfter, serialNumber,
			leafCertTTL, intermediateCertTTL, typeString, mountPath, rootPKIPath,
			rootPKINamespace, intermediatePKIPath, intermediatePKINamespace, caFile,
			caPath, keyFile, certFile, tlsServerName, tlsSkipVerify, privateKeyType,
			csrMaxConcurrent, csrMaxPerSecond, leafCertTTL, rootCertTTL, address,
		},
		// also covers /exact path
		"/v1/connect/intentions": {
			description, sourceType, action, sourceName, sourceNS, destinationName, destinationNS,
			sourceType, updatedAt, createdAt, precedence,
		},
		"/v1/coordinate/update": {node, segment, adjustment, errorString, height, vec},
		"/v1/discovery-chain": {
			overrideConnectTO, overrideProtocol, mode, destinationNameU, localServiceAddressU, localServicePortU,
			localServiceSocketPathU, localBindAddressU, localBindPortU, localBindSocketModeU, localBindSocketPathU,
			aliasServiceU, destinationTypeU, destisnationNameU, bindAddressU, bindPortU,
		},

		"/v1/operator/area": {peerDatacenter, retryJoin, useTLS},
		"/v1/operator/autopilot/configuration": {
			cleanupDS, lastContactThreshold, maxTrailingLogs, minQuorum, serverStabilizationT,
			redundancyZoneTag, disableUpgradeM, upgradeVersionTag,
		},

		"/v1/namespace": {name, description, id},
		"/v1/query": {
			name, session, service, samenessGroup, near, nearestN, ignoreCheckIDs, onlyPassing,
			tags, connect, ttl, typeString, removeEmptyTags, nearestN, regexp,
		},
		"/v1/session/create": {lockDelay, node, name, checks, nodeChecks, id, behavior, ttl},

		// catalog endpoints: /register and /deregister
		"/v1/catalog": catalogAllowlist,
		"/v1/txn": append(
			[]string{node, keyString, service, verb, check, session, id, address, index, flags},
			catalogAllowlist...,
		),
	}
	// methods whose request bodies will be audited
	allowedMethods = []string{post, put}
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
	v, found := UnredactedEndpointFields[endpoint]

	if !found {
		var matchingKeySize int
		for k, val := range UnredactedEndpointFields {
			// ensure we always match the longest endpoint
			if strings.Contains(endpoint, k) && len(k) > matchingKeySize {
				matchingKeySize = len(k)
				v = val
			}
		}
	}

	return v != nil && slices.Contains(v, field)
}
