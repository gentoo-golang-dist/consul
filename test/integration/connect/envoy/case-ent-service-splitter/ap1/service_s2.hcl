# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1

services {
  name = "s2"
  port = 8480
  checks = []
  connect {
    sidecar_service {
      checks = []
      proxy {
        upstreams = [
          {
            destination_name = "split-s1-prime"
            local_bind_port  = 5000
          },
          {
            destination_name = "ap1-s1"
            local_bind_port  = 5001
          },
          {
            destination_name = "default-s1"
            local_bind_port  = 5002
          }
        ]
      }
    }
  }
  partition="ap1"
  namespace="bar"
}
