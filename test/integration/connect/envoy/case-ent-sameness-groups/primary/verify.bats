#!/usr/bin/env bats

load helpers

@test "s1 proxy is running correct version" {
  assert_envoy_version 19000
}

@test "s1 proxy admin is up on :19000" {
  retry_default curl -f -s localhost:19000/stats -o /dev/null
}

@test "services should be healthy in primary" {
  assert_service_has_healthy_instances s2 1 primary
}

@test "services should be healthy in primary ap1" {
  assert_service_has_healthy_instances s2 1 primary "" ap1
}

@test "services should be healthy in alpha" {
  assert_service_has_healthy_instances s2 1 alpha
}

@test "peer the two clusters together" {
  retry_default create_peering primary alpha
}

@test "s2 alpha proxies should be healthy in primary" {
  assert_service_has_healthy_instances s2 1 primary "" "" primary-to-alpha
}

@test "s1 upstream should have healthy endpoints for failover target s2" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 failover-target~0~dd412229~s2.default.primary.internal HEALTHY 1

}

@test "s1 upstream should have healthy endpoints for failover target s2 in ap1 partition" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 failover-target~1~dd412229~s2.default.primary.internal HEALTHY 1
}

@test "s1 upstream should have healthy endpoints for failover target s2 in alpha cluster" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 failover-target~2~dd412229~s2.default.primary.internal HEALTHY 1
}

@test "s1 upstream should be able to connect to s2" {
  retry_default assert_upstream_message 5000
}

@test "s1 upstream made 1 connection" {
  assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.failover-target~0~dd412229~s2.default.primary.internal.*cx_total" 1
}

@test "terminate instance of s2 primary envoy which should trigger failover to s2 ap1 when the tcp check fails" {
  kill_envoy s2 primary
}

@test "s1 upstream should be able to connect to s2 in ap1" {
  retry_long assert_upstream_message 5000
}

@test "s1 upstream made 1 connection to s2 ap1" {
  assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.failover-target~1~dd412229~s2.default.primary.internal.*cx_total" 1
}

@test "terminate instance of s2 ap1 envoy which should trigger failover to s2 alpha when the tcp check fails" {
  kill_envoy s2 ap1 
}

@test "s1 upstream should be able to connect to s2 in peer alpha" {
  retry_long assert_upstream_message 5000
}

@test "s1 upstream made 1 connection s2 in alpha" {
  assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.failover-target~2~dd412229~s2.default.primary.internal.*cx_total" 1
}
