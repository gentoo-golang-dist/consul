#!/bin/bash

snapshot_envoy_admin localhost:19000 s1 primary || true
snapshot_envoy_admin localhost:19001 s3-v1 primary || true
snapshot_envoy_admin localhost:19002 s3-v2 primary || true
snapshot_envoy_admin localhost:19003 s3-alt primary || true
snapshot_envoy_admin localhost:19004 mesh-gateway-primary || true
snapshot_envoy_admin localhost:19005 s2 secondary || true
snapshot_envoy_admin localhost:19006 mesh-gateway secondary || true

curl -s 'localhost:8500/v1/discovery-chain/s3?ns=foo' > ${LOG_DIR}/s3-discovery-chain.json
curl -s 'localhost:8500/v1/health/service/mesh-gateway' > ${LOG_DIR}/gateway-primary.json
curl -s 'localhost:8500/v1/health/service/s3?ns=foo' > ${LOG_DIR}/s3-foo.json
curl -s 'localhost:8500/v1/health/service/mesh-gateway?dc=secondary' > ${LOG_DIR}/gateway-secondary.json
curl -s 'localhost:8500/v1/health/service/s2?ns=bar&dc=secondary' > ${LOG_DIR}/s2-bar.json
