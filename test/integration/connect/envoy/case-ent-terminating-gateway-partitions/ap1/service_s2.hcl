# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1

services {
  name = "s2"

  // EDS cannot resolve localhost to an IP address
  port = 8480
}