#!/bin/bash

set -euo pipefail

docker_consul_exec ap1 sh -c "consul services register /workdir/ap1/register/service_s1.hcl"

gen_envoy_bootstrap s1 19000 ap1 0 "-namespace foo -partition ap1"

retry_long nc -z s1-ap1:21000