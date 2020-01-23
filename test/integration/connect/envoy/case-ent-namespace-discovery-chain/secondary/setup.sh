#!/bin/bash

set -eEuo pipefail

gen_envoy_bootstrap s2 19005 secondary 0 "-namespace bar"
gen_envoy_bootstrap mesh-gateway 19006 secondary true
retry_default docker_consul secondary curl -s  "http://localhost:8500/v1/catalog/service/consul?dc=primary" >/dev/null