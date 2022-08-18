#!/bin/bash

set -euo pipefail

docker_consul "primary" namespace write - <<< 'Name = "foo"' > /dev/null
docker_consul "primary" namespace write - <<< 'Name = "bar"' > /dev/null

# wait for bootstrap to apply config entries
wait_for_config_entry ingress-gateway ingress-gateway
wait_for_config_entry proxy-defaults global

register_services primary

gen_envoy_bootstrap ingress-gateway 20000 primary true
gen_envoy_bootstrap s1 19000 primary 0 "-namespace foo"
gen_envoy_bootstrap s2 19001 primary 0 "-namespace bar"
