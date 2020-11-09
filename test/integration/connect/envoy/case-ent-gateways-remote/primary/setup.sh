#!/bin/bash

set -eEuo pipefail

docker_consul "primary" namespace write - <<< 'Name = "foo"' > /dev/null
docker_consul "primary" namespace write - <<< 'Name = "bar"' > /dev/null

register_services primary

gen_envoy_bootstrap s1 19000 primary 0 "-namespace foo"
