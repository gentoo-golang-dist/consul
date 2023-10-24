#!/bin/bash

set -euo pipefail

upsert_config_entry primary '
kind = "proxy-defaults"
name = "global"
config {
  protocol = "tcp"
}
'

upsert_config_entry primary '
kind = "service-resolver"
name = "s3"
failover = {
  "*" = {
    targets = [
      { peer = "primary-to-alpha", service = "s2" },
      { service = "s2" },
    ]
    policy = {
      mode = "order-by-locality"
    }
  }
}
'

register_services primary

gen_envoy_bootstrap s1 19000 primary
gen_envoy_bootstrap s2 19001 primary
