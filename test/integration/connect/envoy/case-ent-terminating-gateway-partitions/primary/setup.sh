#!/bin/bash
# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1

set -euo pipefail

upsert_config_entry primary '
kind      = "proxy-defaults"
name      = "global"
partition = "ap1"
config {
  protocol = "http"
}
'

upsert_config_entry primary '
kind      = "proxy-defaults"
name      = "global"
config {
  protocol = "http"
}
'

upsert_config_entry primary '
kind = "terminating-gateway"
name = "terminating-gateway"
partition = "ap1"
services = [
  {
    name = "s2"
  }
]
'

upsert_config_entry primary '
kind     = "service-defaults"
name     = "s2"
partition = "ap1"
protocol = "http"
'

upsert_config_entry primary '
kind      = "service-resolver"
name      = "s2-ap1"
redirect {
  service   = "s2"
  partition = "ap1"
}
'

register_services primary
gen_envoy_bootstrap s1 19000
