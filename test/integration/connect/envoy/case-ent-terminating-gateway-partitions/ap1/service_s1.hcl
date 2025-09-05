# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1

services {
  id = "s1"
  name = "s1"
  port = 8080
  partition = "ap1"
  connect {
    sidecar_service {
      proxy {
        upstreams = [
          {
            destination_name = "s2"
            local_bind_port = 5000
          }
        ]
      }
    }
  }
}
