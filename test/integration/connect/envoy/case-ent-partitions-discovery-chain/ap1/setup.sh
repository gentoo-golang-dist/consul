#!/bin/bash

set -euo pipefail

# Setup a namespace
docker_consul "primary" namespace write -partition=ap1 - <<< 'Name = "bar"' > /dev/null

register_services ap1

gen_envoy_bootstrap s1 19003 ap1 0 "-partition ap1 -namespace bar"
gen_envoy_bootstrap s2 19004 ap1 0 "-partition ap1"
gen_envoy_bootstrap s3 19005 ap1 0 "-partition ap1"