#!/bin/bash

set -euo pipefail

register_services ap1

gen_envoy_bootstrap s2 19002 ap1 0 "-partition ap1"
gen_envoy_bootstrap s3 19003 ap1 0 "-partition ap1"