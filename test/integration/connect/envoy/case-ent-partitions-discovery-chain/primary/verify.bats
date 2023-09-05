#!/usr/bin/env bats

load helpers

@test "s1 proxy is running correct version" {
  assert_envoy_version 19000
}

@test "s1 proxy admin is up on :19000" {
  retry_default curl -f -s localhost:19000/stats -o /dev/null
}

@test "s1 upstream should have healthy endpoints for s2.default.ap1" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 s2.default.ap1 HEALTHY 1
}

@test "s1 upstream should have healthy endpoints for s3.default.ap1" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 s3.default.ap1 HEALTHY 1
}

@test "s1 upstream should be able to connect to s2 in partition ap1" {
  retry_default assert_upstream_message 5000
}

@test "s1 upstream made 1 connection to s2" {
  assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.s2.default.ap1.primary.*cx_total" 1
}

@test "s1 upstream should be able to connect to the local s3" {
  retry_default assert_upstream_message 5001
}

@test "s1 upstream made 1 connection to the local s3" {
  assert_envoy_aggregate_metric_at_least 127.0.0.1:19000 "cluster.s3.default.primary.*cx_total" 1
}

@test "s1 upstream should be able to connect to s3 in partition ap1" {
  run retry_default curl -s -d redirected localhost:5001/ap1/echo
  [ "$status" -eq 0 ]
  [[ "$output" == *"redirected"* ]]
}

@test "s1 upstream made 1 connection to s3 in partition ap1" {
  assert_envoy_aggregate_metric_at_least 127.0.0.1:19000 "cluster.s3.default.ap1.primary.*cx_total" 1
}

@test "s2 upstream should be able to connect to the local s1" {
  retry_default assert_upstream_message 5002
}

@test "s2 upstream made 1 connection to the local s1" {
  assert_envoy_aggregate_metric_at_least 127.0.0.1:19001 "cluster.s1.default.primary.*cx_total" 1
}

@test "s2 upstream should be able to directly connect to s1 in partition ap1 and ns bar" {
  retry_default assert_upstream_message 5003
}

@test "s2 upstream made 1 direct connection to s1 in ap1 and ns bar" {
  assert_envoy_metric_at_least 127.0.0.1:19001 "cluster.s1.bar.ap1.primary.*cx_total" 1
}

@test "s2 upstream should have healthy endpoints for s1.bar.ap1" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19001 s1.bar.ap1 HEALTHY 1
}

@test "s2 upstream should be able to route to s1 in partition ap1 and ns bar" {
  run retry_default curl -s -d redirected localhost:5002/s1-ap1/echo
  [ "$status" -eq 0 ]
  [[ "$output" == *"redirected"* ]]
}

@test "s2 upstream made 1 routed connection to s1 in partition ap1 and ns bar" {
  assert_envoy_aggregate_metric_at_least 127.0.0.1:19001 "cluster.s1.bar.ap1.primary.*cx_total" 2
}
