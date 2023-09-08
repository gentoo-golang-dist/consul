#!/usr/bin/env bats

load helpers

@test "s2 proxy is running correct version" {
  assert_envoy_version 19003
}

@test "s2 proxy admin is up on :19003" {
  retry_default curl -f -s localhost:19003/stats -o /dev/null
}

@test "s2 upstream should have healthy endpoints for s1.bar.ap1" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19003 s1.bar.ap1 HEALTHY 1
}

@test "s2 upstream should be able to connect to s1 in partition ap1" {
  retry_default assert_upstream_message 5001
}

@test "s2 upstream made 1 connection to ap1 s1" {
  assert_envoy_metric_at_least 127.0.0.1:19003 "cluster.s1.bar.ap1.primary.*cx_total" 1
}

@test "s2 upstream should have healthy endpoints for default s1.default" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19003 s1.default HEALTHY 1
}

@test "s2 upstream should be able to connect to default s1" {
  retry_default assert_upstream_message 5002
}

@test "s2 upstream made 1 connection to default s1" {
  assert_envoy_metric_at_least 127.0.0.1:19003 "cluster.s1.default.primary.internal.*upstream_rq_total" 1
}

@test "reset envoy statistics" {
  reset_envoy_metrics 127.0.0.1:19003
  retry_long assert_envoy_metric 127.0.0.1:19003 "cluster.s1.default.primary.internal.*upstream_rq_total" 0
}

@test "s2 upstream should be split between partition and default dc" {
  retry_long assert_url_header "http://127.0.0.1:5000/" "x-test-split" "primary"
  [ "$status" -eq 0 ]
  retry_long assert_url_header "http://127.0.0.1:5000/" "x-test-split" "ap1"
  [ "$status" -eq 0 ]
  retry_long assert_url_header "http://127.0.0.1:5000/" "x-test-split-the-split" "split"
  [ "$status" -eq 0 ]
  retry_long assert_expected_fortio_name s1 127.0.0.1 5000
  retry_long assert_expected_fortio_name s1-ap1 127.0.0.1 5000
}

@test "s2 upstream made at least 1 connection to primary s1 split" {
  retry_long assert_envoy_metric_at_least 127.0.0.1:19003 "cluster.s1.default.primary.internal.*upstream_rq_total" 1
}

@test "s2 upstream made at least 1 connection to ap1 s1 split" {
  retry_long assert_envoy_metric_at_least 127.0.0.1:19003 "cluster.s1.bar.ap1.primary.internal.*upstream_rq_total" 1
}
