#!/usr/bin/env bats

load helpers

@test "s2 in partition ap1 should be able to connect to s3 in the default partition" {
  run retry_default curl -s -d redirected localhost:5003/default/echo
  [ "$status" -eq 0 ]
  [[ "$output" == *"redirected"* ]]
}

@test "s2 upstream made 1 connection to s3 in partition default" {
  assert_envoy_aggregate_metric_at_least 127.0.0.1:19002 "cluster.s3.default.primary.*cx_total" 1
}