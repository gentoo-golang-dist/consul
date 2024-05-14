#!/bin/bash

set -euo pipefail

docker_consul "primary" namespace write - <<< 'Name = "foo"' > /dev/null
docker_consul "primary" namespace write - <<< 'Name = "bar"' > /dev/null

upsert_config_entry primary '
kind = "proxy-defaults"
name = "global"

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
        hosts     = ["foo.example.com"]
        tls {
          sds {
            cluster_name  = "sds-cluster"
            cert_resource = "foo.example.com"
          }
        }
      },
      {
        # Route to s2 on a differet domain with different cert
        name      = "s2"
        namespace = "bar"
        hosts     = ["www.example.com"]
        tls {
          sds {
            cluster_name  = "sds-cluster"
            cert_resource = "www.example.com"
          }
        }
      }
    ]
  }
]
'

register_services primary

gen_envoy_bootstrap ingress-gateway 20000 primary true
gen_envoy_bootstrap s1 19000 primary 0 "-namespace foo"
gen_envoy_bootstrap s2 19001 primary 0 "-namespace bar"
