#!/bin/bash

set -euo pipefail

register_services ap1
gen_envoy_bootstrap s1 19001 ap1 0 "-partition ap1"
gen_envoy_bootstrap terminating-gateway 20000 ap1 true "-partition ap1"
