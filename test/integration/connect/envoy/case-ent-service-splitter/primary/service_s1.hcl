# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1

services {
  name = "s1"
  port = 8080
  checks = []
  connect {
    sidecar_service {
      checks = []
      proxy {
        upstreams = [
          {
            destination_name = "split-s2"
            local_bind_port  = 5000
          },
          {
            destination_name = "ap1-s2"
            local_bind_port  = 5001
          },
          {
            destination_name = "local-s2"
            local_bind_port  = 5002
          },
          {
            destination_name = "complex-split"
            local_bind_port  = 5003
          },
        ]
      }
    }
  }
}
