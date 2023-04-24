#!/bin/bash

snapshot_envoy_admin localhost:19000 s1 primary || true
snapshot_envoy_admin localhost:19001 s3 primary || true
snapshot_envoy_admin localhost:19002 s2 ap1 || true
snapshot_envoy_admin localhost:19003 s3 ap1 || true