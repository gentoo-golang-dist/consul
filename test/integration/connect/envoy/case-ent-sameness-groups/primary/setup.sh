#!/bin/bash

set -euo pipefail

upsert_config_entry primary '
kind      = "proxy-defaults"
name      = "global"
partition = "default"
mesh_gateway {
  mode = "remote"
}
'

upsert_config_entry primary '
kind      = "sameness-group"
name      = "mine"
partition = "default"
default_for_failover = true
include_local = true
members = [
  {partition = "ap1"},
  {peer = "primary-to-alpha"},
]
'


register_services primary

gen_envoy_bootstrap s1 19000
gen_envoy_bootstrap s2 19001
