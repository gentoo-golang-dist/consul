#!/usr/bin/env bats

load helpers

@test "s2 in partition ap1 should be able to connect to the local s3 in ap1" {
  retry_default assert_upstream_message 5003
}

@test "s2 in partition ap1 made 1 connection to the local s3 in ap1" {
  assert_envoy_aggregate_metric_at_least 127.0.0.1:19004 "cluster.s3.default.ap1.*cx_total" 1
}

@test "s2 in partition ap1 should be able to connect to s3 in the default partition" {
  run retry_default curl -s -d redirected localhost:5003/default/echo
  [ "$status" -eq 0 ]
  [[ "$output" == *"redirected"* ]]
}

@test "s2 upstream made 1 connection to s3 in partition default" {
  assert_envoy_aggregate_metric_at_least 127.0.0.1:19004 "cluster.s3.default.primary.*cx_total" 1
}