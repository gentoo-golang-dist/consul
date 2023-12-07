# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1

services {
  id   = "s2-v2"
  name = "s2"
  port = 8183

  connect {
    sidecar_service {
      port = 40300
    }
  }

  locality {
    region = "us-east-1"
    zone = "us-east-1b"
  }
}
