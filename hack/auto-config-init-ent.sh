#!/bin/bash

set -euo pipefail

# Remove undesirable side effects of CDPATH variable
unset CDPATH

die() {
    echo "ERROR: $1" >&2
    exit 1
}

# checking for programs
for program in \
    docker \
    consul \
    jwt \
    ; do
    if ! command -v "${program}" >/dev/null 2>&1; then
        case "${program}" in
            jwt)
                die "Missing required program '${program}'. Please install this first on your PATH from https://github.com/mike-engel/jwt-cli"
                ;;
            *)
                die "Missing required program '${program}'. Please install this first on your PATH."
                ;;
        esac
    fi
done

cd "$(dirname "$0")"

generate_certs() {
    mkdir -p tls

    local ca_public="tls/consul-agent-ca.pem"
    local ca_private="tls/consul-agent-ca-key.pem"

    if [[ ! -f "${ca_public}" ]] || [[ ! -f "${ca_private}" ]]; then
        rm -f "${ca_public}" "${ca_private}"
        ( cd tls ; consul tls ca create)
    fi

    local cert_public="tls/dc1-server-consul-0.pem"
    local cert_private="tls/dc1-server-consul-0-key.pem"

    if [[ ! -f "${cert_public}" ]] || [[ ! -f "${cert_private}" ]]; then
        rm -f "${cert_public}" "${cert_private}"
        ( cd tls ; consul tls cert create -server)
    fi
}


generate_jwts() {
    local node="$1"
    local partition="${2:-}"

    local public="jwt.pem"
    local private="jwt-key.pem"
    local token

    if [[ -n "${partition}" ]]; then
        token="node-${node}.${partition}.token"
    else
        token="node-${node}.token"
    fi

    if [[ ! -f "${private}" ]] || [[ ! -f "${public}" ]]; then
        echo ">>> Creating RSA 4096 bit keypair for signing JWTs"
        openssl genrsa -out "${private}" 4096
        openssl rsa -in "${private}" -pubout -out "${public}"
        rm -f "*.token"
    fi

    if [[ ! -f "${token}" ]]; then
        echo ">>> Creating JWT for node ${node} in partition ${partition}"
        jwt encode \
            --alg RS256 \
            --secret "@${private}" \
            --aud consul-aud \
            --iss consul-iss \
            --exp "+24h" \
            --payload "http://consul.internal/node_name=${node}" \
            --payload "http://consul.internal/partition=${partition}" > "${token}"
    fi

    echo ">>> Verifying JWT for node ${node} in partition ${partition} in file ${token}"
    jwt decode $(cat "${token}") --alg RS256 --secret "@${public}"
}

generate_certs
generate_jwts consul-client part1

docker rm -f consul-server &>/dev/null || true
docker rm -f consul-client &>/dev/null || true

echo ">>> Launching Consul in dc1"

cat > server.hcl <<EOF
log_level          = "trace"
node_name          = "consul-server"
server             = true
client_addr        = "0.0.0.0"
bind_addr          = "0.0.0.0"
bootstrap_expect   = 1
datacenter         = "dc1"
primary_datacenter = "dc1"
acl {
  enabled        = true
  default_policy = "deny"

  tokens {
    master = "root"
    agent  = "root"
  }
}
auto_config {
  authorization {
    enabled = true
    static {
      bound_issuer    = "consul-iss"
      bound_audiences = ["consul-aud"]
      claim_mappings = {
        "http://consul.internal/node_name" = "node_name"
        "http://consul.internal/partition" = "partition"
      }
      jwt_supported_algs       = ["RS256"]
      jwt_validation_pub_keys = [ $(cat jwt.pem  | jq -s -R .) ]
    }
  }
}
connect {
  enabled = true
}
encrypt                = "aPuGh+5UDskRAbkLaXRzFoSOcSM+5vAK+NEYOWHJH7w="
verify_incoming        = true
verify_outgoing        = true
verify_server_hostname = true
ca_file                = "/consul/config/tls/consul-agent-ca.pem"
cert_file              = "/consul/config/tls/dc1-server-consul-0.pem"
key_file               = "/consul/config/tls/dc1-server-consul-0-key.pem"
EOF

docker run -d --name consul-server \
    -e CONSUL_LICENSE_PATH=/consul/license.txt \
    -v "${CONSUL_LICENSE_PATH}:/consul/license.txt:ro"\
    -v "$(pwd)/server.hcl:/consul/config/server.hcl:ro" \
    -v "$(pwd)/tls:/consul/config/tls:ro" \
    consul-dev:latest agent
    # consul-dev:latest agent -dev

CONSUL_IP_SERVER="$(docker inspect -f '{{.NetworkSettings.Networks.bridge.IPAddress}}' consul-server)"
echo ">>> Consul server has IP ${CONSUL_IP_SERVER}"

echo ">>> create partition 'part1'"
while ! docker exec -it consul-server consul admin-partition create -name part1 -token=root; do
    :
done

cat > client.hcl <<EOF
log_level = "trace"
node_name = "consul-client"
partition = "part1"
data_dir  = "/consul/data"
ports = {
  https = 8501
  http  = 8500
}
auto_config {
  enabled          = true
  intro_token_file = "/consul/token.jwt"
  server_addresses = [ "${CONSUL_IP_SERVER}" ]
}

verify_incoming        = false
verify_outgoing        = true
verify_server_hostname = true
ca_file                = "/consul/config/tls/consul-agent-ca.pem"
EOF

docker run -d --name consul-client \
    -e CONSUL_LICENSE_PATH=/consul/license.txt \
    -v "${CONSUL_LICENSE_PATH}:/consul/license.txt:ro"\
    -v "$(pwd)/client.hcl:/consul/config/server.hcl:ro" \
    -v "$(pwd)/tls:/consul/config/tls:ro" \
    -v "$(pwd)/node-consul-client.part1.token:/consul/token.jwt" \
    consul-dev:latest agent
