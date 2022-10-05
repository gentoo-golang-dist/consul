#!/bin/bash

set -euo pipefail

docker_consul "primary" namespace create -name foo -partition ap1 > /dev/null

# wait for bootstrap to apply config entries
wait_for_config_entry ingress-gateway ingress-gateway

docker_consul_exec primary sh -c "consul services register /workdir/primary/register/service_gateway.hcl"

gen_envoy_bootstrap ingress-gateway 20000 primary true
