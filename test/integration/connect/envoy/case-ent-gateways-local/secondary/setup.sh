#!/bin/bash

set -eEuo pipefail

wait_for_namespace foo secondary
wait_for_namespace bar secondary

register_services secondary

gen_envoy_bootstrap s2 19001 secondary 0 "-namespace bar"
gen_envoy_bootstrap mesh-gateway 19003 secondary true
retry_default docker_consul secondary curl -s  "http://localhost:8500/v1/catalog/service/consul?dc=primary" >/dev/null
