#!/bin/bash
# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1


set -euo pipefail

# Setup a namespace
docker_consul "primary" namespace write -partition=ap1 - <<< 'Name = "bar"' > /dev/null

upsert_config_entry primary '
kind = "proxy-defaults"
name = "global"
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
kind = "service-splitter"
name = "split-s2"
splits = [
  {
    Weight  = 50
    Service = "local-s2"
    ResponseHeaders {
      Set {
        "x-test-split" = "primary"
      }
    }
  },
  {
    Weight  = 50
    Service = "ap1-s2"
    ResponseHeaders {
      Set {
        "x-test-split" = "ap1"
      }
    }
  },
]
'

upsert_config_entry primary '
kind = "service-splitter"
name = "complex-split"
splits = [
  {
    Weight  = 15
    Service = "local-s2"
    ResponseHeaders {
      Set {
        "x-test-split" = "primary"
      }
    }
  },
  {
    Weight  = 75
    Service = "ap1-s2"
    ResponseHeaders {
      Set {
        "x-test-split" = "ap1-s2"
      }
    }
  },
  {
    Weight  = 10
    Service = "s3"
    ResponseHeaders {
      Set {
        "x-test-split" = "s3"
      }
    }
  },
]
'

upsert_config_entry primary '
kind = "service-splitter"
name = "split-s1-prime"
partition = "ap1"
namespace = "bar"
splits = [
  {
    Weight  = 100
    Service = "split-s1"
    ResponseHeaders {
      Set {
        "x-test-split-the-split" = "split"
      }
    }
  },
]
'

upsert_config_entry primary '
kind = "service-splitter"
name = "split-s1"
partition = "ap1"
namespace = "bar"
splits = [
  {
    Weight  = 50
    Service = "default-s1"
    ResponseHeaders {
      Set {
        "x-test-split" = "primary"
      }
    }
  },
  {
    Weight  = 50
    Service = "ap1-s1"
    ResponseHeaders {
      Set {
        "x-test-split" = "ap1"
      }
    }
  },
]
'

upsert_config_entry primary '
kind = "service-resolver"
name = "local-s2"
redirect = {
  service = "s2"
}
'

upsert_config_entry primary '
kind = "service-resolver"
name = "ap1-s2"
redirect = {
  service   = "s2"
  partition = "ap1"
  namespace = "bar"
}
'

upsert_config_entry primary '
kind = "service-resolver"
name = "ap1-s1"
partition = "ap1"
namespace = "bar"
redirect = {
  service   = "s1"
  partition = "ap1"
  namespace = "bar"
}
'

upsert_config_entry primary '
kind = "service-resolver"
name = "default-s1"
partition = "ap1"
namespace = "bar"
redirect = {
  service   = "s1"
  partition = "default"
  namespace = "default"
}
'

register_services primary

gen_envoy_bootstrap s1 19000 primary
gen_envoy_bootstrap s2 19001 primary
gen_envoy_bootstrap s3 19004 primary
