#!/bin/bash
# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: MPL-2.0

set -euo pipefail

upsert_config_entry alpha '
kind      = "sameness-group"
name      = "mine"
partition = "default"
default_for_failover = true
include_local = true
members = [
  {peer = "alpha-to-primary"},
]
'

upsert_config_entry alpha '
kind = "exported-services"
name = "default"
services = [
  {
    name = "s2"
    consumers = [
      {
        peer = "alpha-to-primary"
      }
    ]
  }
]
'

register_services alpha

gen_envoy_bootstrap s2 19003 alpha
gen_envoy_bootstrap mesh-gateway 19004 alpha true
