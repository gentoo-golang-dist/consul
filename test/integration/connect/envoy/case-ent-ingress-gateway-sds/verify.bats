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
  assert_proxy_presents_cert_uri localhost:21001 s2 "" "bar"
}

@test "s2 proxy should be healthy" {
  assert_service_has_healthy_instances s2 1 "" "bar"
}

@test "s1 upstream should have healthy endpoints for s2" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 s2.bar.primary HEALTHY 1
}

@test "ingress-gateway should have healthy endpoints for s1" {
   assert_upstream_has_endpoints_in_status 127.0.0.1:20000 s1 HEALTHY 1
}

@test "ingress-gateway should have healthy endpoints for s2" {
   assert_upstream_has_endpoints_in_status 127.0.0.1:20000 s2 HEALTHY 1
}

@test "ingress should be able to connect to s1 using a user-specified Host" {
  assert_expected_fortio_name s1 https://foo.example.com 9998
}

@test "ingress should serve SDS-supplied cert for specific service" {
  # Make sure the Cert was the one SDS served and didn't just happen to have the
  # right domain from Connect.
  assert_cert_signed_by_ca /workdir/test-sds-server/certs/ca-root.crt \
    localhost:9998 foo.example.com
}

@test "ingress should serve SDS-supplied cert for second specific service on same http listener" {
  # Make sure the Cert was the one SDS served and didn't just happen to have the
  # right domain from Connect. This also ensures that listeners work when we've
  # had to split their routing tables due to different certs for different
  # hostnames.
  assert_cert_signed_by_ca /workdir/test-sds-server/certs/ca-root.crt \
    localhost:9998 www.example.com
}
