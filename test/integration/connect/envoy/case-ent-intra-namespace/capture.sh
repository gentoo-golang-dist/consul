#!/bin/bash

snapshot_envoy_admin localhost:19000 s1 primary || true
snapshot_envoy_admin localhost:19001 s2 primary || true

curl -s 'localhost:8500/v1/discovery-chain/s2?ns=foo' > ${LOG_DIR}/s2-discovery-chain.json