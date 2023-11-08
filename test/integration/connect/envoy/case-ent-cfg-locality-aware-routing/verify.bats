#!/usr/bin/env bats

load helpers

@test "s1 proxy admin is up on :19000" {
  retry_default curl -f -s localhost:19000/stats -o /dev/null
}

@test "s2 proxy admin is up on :19001" {
  retry_default curl -f -s localhost:19001/stats -o /dev/null
}

@test "s2-v1 proxy admin is up on :19002" {
  retry_default curl -f -s localhost:19002/stats -o /dev/null
}

@test "s2-v2 proxy admin is up on :19003" {
  retry_default curl -f -s localhost:19003/stats -o /dev/null
}

@test "s2 proxies should be healthy" {
  assert_service_has_healthy_instances s2 3
}

@test "s1 upstream should have healthy endpoints for s2" {
  assert_upstream_has_endpoints_in_status 127.0.0.1:19000 s2.default.primary HEALTHY 3
}

@test "s1 proxy is configured with the expected envoy failover priorities" {
  run get_envoy_endpoints_configs localhost:19000
  [ "$status" == 0 ]

  # We have to invert the cluster_name check here, since in Envoy <1.26 it is not populated on outbound clusters.
  [ "$(echo "$output" | jq -r 'select(.cluster_name | . == null or (contains("local_") | not)).endpoints | length')" == "3" ]
  [ "$(echo "$output" | jq -r 'select(.cluster_name | . == null or (contains("local_") | not)).endpoints[] | select(.lb_endpoints[0].endpoint.address.socket_address.port_value == 40100).priority')" == "null" ]
  [ "$(echo "$output" | jq -r 'select(.cluster_name | . == null or (contains("local_") | not)).endpoints[] | select(.lb_endpoints[0].endpoint.address.socket_address.port_value == 40200).priority')" == "2" ]
  [ "$(echo "$output" | jq -r 'select(.cluster_name | . == null or (contains("local_") | not)).endpoints[] | select(.lb_endpoints[0].endpoint.address.socket_address.port_value == 40300).priority')" == "1" ]
}
