#!/usr/bin/env bats

load helpers

@test "s2 proxy is running correct version" {
  assert_envoy_version 19005
}

@test "s2 proxy admin is up on :19005" {
  retry_default curl -f -s localhost:19005/stats -o /dev/null
}

@test "gateway-secondary proxy admin is up on :19006" {
  retry_default curl -f -s localhost:19006/stats -o /dev/null
}

@test "s2 proxy listener should be up and have right cert" {
  assert_proxy_presents_cert_uri localhost:21000 s2 secondary bar
}

@test "s2 proxy should be healthy" {
  assert_service_has_healthy_instances s2 1 secondary bar
}

@test "gateway-secondary is used for the upstream connection" {
  assert_envoy_metric_at_least 127.0.0.1:19006 "cluster.default.s2.bar.secondary.*cx_total" 1
}
