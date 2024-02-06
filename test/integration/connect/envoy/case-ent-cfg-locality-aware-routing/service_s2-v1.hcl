# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1

services {
  id   = "s2-v1"
  name = "s2"
  port = 8182

  connect {
    sidecar_service {
      port = 40200
    }
  }

  locality {
    region = "us-west-2"
    zone = "us-west-2a"
  }
}
