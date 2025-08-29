#!/bin/bash
# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: BUSL-1.1


set -euo pipefail

register_services ap1

gen_envoy_bootstrap s1 19002 ap1 0 "-partition ap1 -namespace bar"
gen_envoy_bootstrap s2 19003 ap1 0 "-partition ap1 -namespace bar"
