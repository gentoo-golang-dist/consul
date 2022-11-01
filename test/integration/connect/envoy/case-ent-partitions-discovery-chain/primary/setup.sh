#!/bin/bash

set -euo pipefail

register_services primary

gen_envoy_bootstrap s1 19000
gen_envoy_bootstrap s3 19001