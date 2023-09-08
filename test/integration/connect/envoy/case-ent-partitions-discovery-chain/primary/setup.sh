#!/bin/bash

set -euo pipefail

upsert_config_entry primary '
kind      = "proxy-defaults"
name      = "global"
partition = "default"

config {
  protocol = "http"
}
'

upsert_config_entry primary '
kind      = "proxy-defaults"
name      = "global"
partition = "ap1"

config {
  protocol = "http"
}
'

upsert_config_entry primary '
kind      = "service-resolver"
name      = "s2-ap1"
partition = "default"

redirect {
  service   = "s2"
  partition = "ap1"
}
'

upsert_config_entry primary '
kind      = "service-resolver"
name      = "s1-ap1"
partition = "default"

redirect {
  service   = "s1"
  partition = "ap1"
  namespace = "bar"
}
'

upsert_config_entry primary '
kind      = "service-router"
name      = "s3"
partition = "default"

routes = [
  {
    match {
      http {
        path_prefix = "/ap1/"
      }
    }
    destination {
      prefix_rewrite = "/"
      service        = "s3"
      partition      = "ap1"
    }
  }
  # Leave a default catch-all to send unmatched traffic to "default/default/s3"
]
'

upsert_config_entry primary '
kind      = "service-router"
name      = "s3"
partition = "ap1"
routes = [
  {
    match {
      http {
        path_prefix = "/default/"
      }
    }
    destination {
      prefix_rewrite = "/"
      service        = "split-s3"
    }
  }
  # Leave a default catch-all to send unmatched traffic to "default/ap1/s3"
]
'

upsert_config_entry primary '
kind      = "service-router"
name      = "s1"
partition = "default"

routes = [
  {
    match {
      http {
        path_prefix = "/s1-ap1/"
      }
    }
    destination {
      prefix_rewrite = "/"
      service        = "s1-ap1"
    }
  }
  # Leave a default catch-all to send unmatched traffic to "default/default/s1"
]
'

upsert_config_entry primary '
kind      = "service-resolver"
name      = "s3-default"
partition = "ap1"
redirect {
  service   = "s3"
  partition = "default"
}
'

upsert_config_entry primary '
kind = "service-splitter"
name = "split-s3"
partition = "ap1"
splits = [
  {
    Weight  = 100
    Service = "s3-default"
    ResponseHeaders {
      Set {
        "x-test-split" = "s3"
      }
    }
  },
]
'

register_services primary

gen_envoy_bootstrap s1 19000
gen_envoy_bootstrap s2 19001
gen_envoy_bootstrap s3 19002
