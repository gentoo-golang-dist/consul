#!/usr/bin/env bats

load helpers

@test "s1 proxy is running correct version" {
  assert_envoy_version 19000
}

@test "s1 proxy admin is up on :19000" {
  retry_default curl -f -s localhost:19000/stats -o /dev/null
}

@test "s2 proxy admin is up on :19001" {
  retry_default curl -f -s localhost:19001/stats -o /dev/null
}

@test "s1 proxy listener should be up and have right cert" {
  assert_proxy_presents_cert_uri localhost:21000 s1 "" "foo"
}

@test "s2 proxy listener should be up and have right cert" {
  assert_proxy_presents_cert_uri localhost:21001 s2 "" "foo"
}

@test "s2 proxy should be healthy" {
  assert_service_has_healthy_instances s2 1 "" "foo"
}

@test "s1 upstream should have healthy endpoints for s2" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 s2.foo.primary HEALTHY 1
}

@test "foo/s1 -> foo/s2 denied" {
  retry_default assert_intention_denied foo/s1 foo/s2
}

@test "s2 should have network rbac rules loaded from xDS" {
  retry_default assert_envoy_network_rbac_policy_count localhost:19001 1
}

@test "s1 upstream should not be able to connect to s2" {
  retry_default must_fail_tcp_connection localhost:5000
}

@test "intention updated to allow connection" {
  upsert_l4_intention "foo/s1" "foo/s2" "allow"
}

@test "foo/s1 -> foo/s2 allowed" {
  retry_default assert_intention_allowed foo/s1 foo/s2
}

@test "s1 upstream should be able to connect to s2" {
  retry_default must_pass_tcp_connection localhost:5000
}
