#!/bin/bash

REQUIRED_SERVICES="s1 s1-sidecar-proxy"
REQUIRED_SERVICES="${REQUIRED_SERVICES} s3-v1 s3-v1-sidecar-proxy"
REQUIRED_SERVICES="${REQUIRED_SERVICES} s3-v2 s3-v2-sidecar-proxy"
REQUIRED_SERVICES="${REQUIRED_SERVICES} s3-alt s3-alt-sidecar-proxy"
REQUIRED_SERVICES="${REQUIRED_SERVICES} s2-secondary s2-sidecar-proxy-secondary"
REQUIRED_SERVICES="${REQUIRED_SERVICES} gateway-primary gateway-secondary"
# REQUIRED_SERVICES="${REQUIRED_SERVICES} tcpdump-primary tcpdump-secondary"
export REQUIRED_SERVICES="${REQUIRED_SERVICES}"
export REQUIRE_SECONDARY=1