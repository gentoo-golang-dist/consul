#!/usr/bin/env bats

load helpers

@test "ingress-gateway should have healthy endpoints for s1" {
   assert_upstream_has_endpoints_in_status 127.0.0.1:20000 s1 HEALTHY 1
}

@test "ingress should be able to connect to s1 using a user-specified Host" {
  assert_expected_fortio_name s1-ap1 foo.example.com 9998
}
