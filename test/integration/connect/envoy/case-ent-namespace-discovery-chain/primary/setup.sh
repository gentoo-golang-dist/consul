#!/bin/bash

set -eEuo pipefail

# initialize some namespaces
docker_consul "primary" namespace write - <<< 'Name = "foo"' > /dev/null
docker_consul "primary" namespace write - <<< 'Name = "bar"' > /dev/null

# setup some config entries - we cannot just put these in the config because they require the namespace initializations
# the ordering here does matter. If done in a different order then we could get errors
docker_consul_exec primary consul config write - < ${CASE_DIR}/data/global.proxy-defaults.hcl
docker_consul_exec primary consul config write - < ${CASE_DIR}/data/s3.foo.service-resolver.hcl
docker_consul_exec primary consul config write - < ${CASE_DIR}/data/alt.foo.service-resolver.hcl
docker_consul_exec primary consul config write - < ${CASE_DIR}/data/s2.bar.service-resolver.hcl
docker_consul_exec primary consul config write - < ${CASE_DIR}/data/s3.foo.service-splitter.hcl
docker_consul_exec primary consul config write - < ${CASE_DIR}/data/s2.bar.service-splitter.hcl
docker_consul_exec primary consul config write - < ${CASE_DIR}/data/s3.foo.service-router.hcl  

register_services primary

# s1 is in namespace default
gen_envoy_bootstrap s1 19000 primary false
# s3 is in namespace foo
gen_envoy_bootstrap s3-v1 19001 primary false "-namespace foo"
gen_envoy_bootstrap s3-v2 19002 primary false "-namespace foo"
gen_envoy_bootstrap s3-alt 19003 primary false "-namespace foo"
gen_envoy_bootstrap mesh-gateway 19004 primary true
retry_default docker_consul primary curl -s "http://localhost:8500/v1/catalog/service/consul?dc=secondary" >/dev/null


