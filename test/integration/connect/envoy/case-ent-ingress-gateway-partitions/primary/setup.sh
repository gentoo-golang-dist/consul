#!/bin/bash

set -euo pipefail

docker_consul "primary" namespace create -name foo -partition ap1 > /dev/null

upsert_config_entry primary '
kind      = "proxy-defaults"
name      = "global"
partition = "ap1"

config {
  protocol = "http"
}
'

upsert_config_entry primary '
kind = "ingress-gateway"
name = "ingress-gateway"

listeners = [
  {
    port     = 9998
    protocol = "http"
    services = [
      {
        name      = "s1"
        namespace = "foo"
        partition = "ap1"
        hosts     = ["foo.example.com"]
      }
    ]
  }
]
'

docker_consul_exec primary sh -c "consul services register /workdir/primary/register/service_gateway.hcl"

gen_envoy_bootstrap ingress-gateway 20000 primary true
