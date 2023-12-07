#!/bin/bash

set -euo pipefail

upsert_config_entry primary '
kind      = "sameness-group"
name      = "mine"
partition = "ap1"
default_for_failover = true
include_local = true
members = [
  {partition = "default"},
  {peer = "primary-to-alpha"},
]
'

upsert_config_entry primary '
kind = "exported-services"
name = "ap1"
partition = "ap1"
services = [
  {
    name = "s2"
    consumers = [
      {
        sameness_group = "mine"
      }
    ]
  }
]
'

register_services ap1

gen_envoy_bootstrap s2 19002 ap1 0 "-partition ap1"
