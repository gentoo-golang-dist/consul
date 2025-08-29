#!/usr/bin/env bats

load helpers

@test "s1 proxy is running correct version" {
  assert_envoy_version 19000
}

@test "s1 proxy admin is up on :19000" {
  retry_default curl -f -s localhost:19000/stats -o /dev/null
}

@test "s1 upstream should have healthy endpoints for s2.bar.ap1" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 s2.bar.ap1 HEALTHY 1
}

@test "s1 upstream should be able to connect to s2 in partition ap1" {
  retry_default assert_upstream_message 5001
}

@test "s1 upstream made 1 connection to ap1 s2" {
  assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.s2.bar.ap1.primary.internal.*upstream_rq_total" 1
}

@test "s1 upstream should have healthy endpoints for local s2.default" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 s2.default HEALTHY 1
}

@test "s1 upstream should be able to connect to local s2" {
  retry_default assert_upstream_message 5002
}

@test "s1 upstream made 1 connection to local s2" {
  assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.s2.default.primary.internal.*upstream_rq_total" 1
}

@test "reset envoy statistics" {
  reset_envoy_metrics 127.0.0.1:19000
  retry_long assert_envoy_metric 127.0.0.1:19000 "cluster.s2.default.primary.internal.*upstream_rq_total" 0
}

@test "s1 upstream should be split between partition and local dc" {
  retry_long assert_url_header "http://127.0.0.1:5000/" "x-test-split" "primary"
  [ "$status" -eq 0 ]
  retry_long assert_url_header "http://127.0.0.1:5000/" "x-test-split" "ap1"
  [ "$status" -eq 0 ]
  retry_long assert_expected_fortio_name s2 127.0.0.1 5000
  retry_long assert_expected_fortio_name s2-ap1 127.0.0.1 5000
}

@test "s1 upstream made at least 1 connection to primary s2 split" {
  retry_long assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.s2.default.primary.internal.*upstream_rq_total" 1
}

@test "s1 upstream made at least 1 connection to ap1 s2 split" {
  retry_long assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.s2.bar.ap1.primary.internal.*upstream_rq_total" 1
}

@test "reset envoy statistics for complex splitting" {
  reset_envoy_metrics 127.0.0.1:19000
  retry_long assert_envoy_metric 127.0.0.1:19000 "cluster.s2.default.primary.internal.*upstream_rq_total" 0
  retry_long assert_envoy_metric 127.0.0.1:19000 "cluster.s2.bar.ap1.primary.internal.*upstream_rq_total" 0
  retry_long assert_envoy_metric 127.0.0.1:19000 "cluster.s3.default.primary.internal.*upstream_rq_total" 0
}

@test "s1 upstream should be split between three services" {
  retry_long assert_url_header "http://127.0.0.1:5003/" "x-test-split" "primary"
  [ "$status" -eq 0 ]
  retry_long assert_url_header "http://127.0.0.1:5003/" "x-test-split" "ap1-s2"
  [ "$status" -eq 0 ]
  retry_long assert_url_header "http://127.0.0.1:5003/" "x-test-split" "s3"
  [ "$status" -eq 0 ]
  retry_long assert_expected_fortio_name s2 127.0.0.1 5003
  retry_long assert_expected_fortio_name s2-ap1 127.0.0.1 5003
  retry_long assert_expected_fortio_name s3 127.0.0.1 5003
}

@test "s1 upstream made at least 1 connection to complex primary s2 split" {
  retry_long assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.s2.default.primary.internal.*upstream_rq_total" 1
}

@test "s1 upstream made at least 1 connection to complex ap1 s2 split" {
  retry_long assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.s2.bar.ap1.primary.internal.*upstream_rq_total" 1
}

@test "s1 upstream made at least 1 connection to complex primary s3 split" {
  retry_long assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.s3.default.primary.internal.*upstream_rq_total" 1
}
