#!/bin/bash

snapshot_envoy_admin localhost:20000 ingress-gateway primary || true

snapshot_envoy_admin localhost:19000 s1 ap1 || true