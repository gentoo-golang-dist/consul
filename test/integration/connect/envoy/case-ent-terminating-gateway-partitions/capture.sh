#!/bin/bash

snapshot_envoy_admin localhost:20000 terminating-gateway ap1 || true

snapshot_envoy_admin localhost:19000 s1 primary || true
snapshot_envoy_admin localhost:19001 s1 ap1 || true
