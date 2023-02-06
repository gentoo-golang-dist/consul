#!/usr/bin/env bats

load helpers

@test "s1 proxy is running correct version" {
  assert_envoy_version 19000
}

@test "s1 proxy admin is up on :19000" {
  retry_default curl -f -s localhost:19000/stats -o /dev/null
}

@test "s3-v1 proxy admin is up on :19001" {
  retry_default curl -f -s localhost:19001/stats -o /dev/null
}

@test "s3-v2 proxy admin is up on :19002" {
  retry_default curl -f -s localhost:19002/stats -o /dev/null
}

@test "s3-alt proxy admin is up on :19003" {
  retry_default curl -f -s localhost:19003/stats -o /dev/null
}

@test "gateway-primary proxy admin is up on :19004" {
  retry_default curl -f -s localhost:19004/stats -o /dev/null
}

@test "s1 proxy listener should be up and have right cert" {
  assert_proxy_presents_cert_uri localhost:9000 s1 primary default
}

@test "s3-v1 proxy listener should be up and have right cert" {
  assert_proxy_presents_cert_uri localhost:9001 s3 primary foo
}

@test "s3-v2 proxy listener should be up and have right cert" {
  assert_proxy_presents_cert_uri localhost:9002 s3 primary foo
}

@test "s3-alt proxy listener should be up and have right cert" {
  assert_proxy_presents_cert_uri localhost:9003 s3 primary foo
}

@test "s1 upstream should have healthy endpoints for v1.s3.foo" {
  # mesh gateway mode is configured in an upstream override so the cluster name is customized here
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 c225dc1c~v1.s3.foo.primary HEALTHY 1
}

@test "s1 upstream should have healthy endpoints for v2.s3.foo" {
  # mesh gateway mode is configured in an upstream override so the cluster name is customized here
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 c225dc1c~v2.s3.foo.primary HEALTHY 1
}

@test "s1 upstream should have healthy endpoints for alt.s3.foo" {
  # mesh gateway mode is configured in an upstream override so the cluster name is customized here
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 c225dc1c~alt.s3.foo.primary HEALTHY 1
}

@test "s1 upstream should have healthy endpoints for default.s2.bar" {
  # mesh gateway mode is configured in an upstream override so the cluster name is customized here
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 c225dc1c~default.s2.bar.secondary HEALTHY 1
}

@test "gateway-primary should have healthy endpoints for secondary" {
   assert_upstream_has_endpoints_in_status 127.0.0.1:19004 secondary HEALTHY 1
}

@test "s1 upstream should be able to connect to s3" {
  run retry_default curl -s -f -d hello localhost:5000
  [ "$status" -eq 0 ]
  [ "$output" = "hello" ]
}

@test "s1 upstream should be able to connect to s2" {
  run retry_default curl -s -H "x-redirect-s2: yes" -d redirected localhost:5000
  [ "$status" -eq 0 ]
  [ "$output" = "redirected" ]
}

@test "s1 upstream made 1 connection to s2" {
  assert_envoy_metric_at_least 127.0.0.1:19000 "cluster.c225dc1c~default.s2.bar.secondary.*cx_total" 1
}

@test "s1 upstream made 1 connection to s3" {
  assert_envoy_aggregate_metric_at_least 127.0.0.1:19000 "cluster.c225dc1c~.*.s3.foo.primary.*cx_total" 1
}

@test "gateway-primary is used for the upstream connection" {
  assert_envoy_metric_at_least 127.0.0.1:19004 "cluster.secondary.*cx_total" 1
}
