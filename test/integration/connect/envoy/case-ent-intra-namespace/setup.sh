#!/bin/bash

set -eEuo pipefail

docker_consul "primary" namespace write - <<< 'Name = "foo"' > /dev/null

# at least at first these connections should be denied
setup_upsert_l4_intention '*/*' '*/*' "deny"
setup_upsert_l4_intention 'foo/s1' 'foo/s2' "deny"

register_services primary

gen_envoy_bootstrap s1 19000 primary 0 "-namespace foo"
gen_envoy_bootstrap s2 19001 primary 0 "-namespace foo"
