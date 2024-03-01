#!/bin/bash
set -euo pipefail

TEST_CONSUL_ROOT_TOKEN="root"

TEST_JWT_PROVIDER_PUB_KEY_PATH="jwt-provider-pub-key.pem"
TEST_JWT_PROVIDER_PRIV_KEY_PATH="jwt-provider-priv-key.pem"
TEST_JWT_ISSUER="http://consul.test"
TEST_JWT_AUDIENCE="consul-cli"

TEST_CONSUL_AUTH_METHOD_NAME="jwt-test"
TEST_CONSUL_AUTH_METHOD_CONFIG_PATH="jwt-auth-method-config.json"

TEST_SERVICE_NAME="test-service"
TEST_SERVICE_NAMESPACE="testing"

TEST_BEARER_TOKEN_PATH="jwt-test.bearer.token"
TEST_CONSUL_TOKEN_PATH="jwt-test.consul.token"

function die {
    echo "ERROR: $1" >&2
    exit 1
}

function main {
  # checking for dependencies
  # secint lives here: https://github.com/banks/secint
  for program in \
      jq \
      envsubst \
      secint \
      consul \
      ; do
      if ! command -v "${program}" >/dev/null 2>&1; then
          die "Missing required program '${program}'. Please install this first on your PATH."
      fi
  done

  cd "$(dirname "$0")"
  mkdir -p tmp
  cat > tmp/dev.hcl <<EOF
  acl {
    enabled        = true
    default_policy = "deny"
    tokens {
      master = "$TEST_CONSUL_ROOT_TOKEN"
      agent  = "$TEST_CONSUL_ROOT_TOKEN"
    }
  }
EOF
  if ! consul info -token=root >/dev/null 2>&1 ; then
      die "consul not running; please run it as 'consul agent -dev -config-file tmp/dev.hcl"
  fi

  # initialize jwt provider
  echo "initializing JWT token provider keypair"
  secint init
  mv secint-priv-key.pem $TEST_JWT_PROVIDER_PRIV_KEY_PATH
  mv secint-pub-key.pem $TEST_JWT_PROVIDER_PUB_KEY_PATH

  # create namespace
  echo "creating $TEST_SERVICE_NAMESPACE namespace"
  consul namespace create \
    -token $TEST_CONSUL_ROOT_TOKEN \
    -name $TEST_SERVICE_NAMESPACE

  # create auth method
  echo "creating $TEST_CONSUL_AUTH_METHOD_NAME auth method"
  export TEST_JWT_PROVIDER_PUB_KEY=$(awk '{printf "%s\\n", $0}' $TEST_JWT_PROVIDER_PUB_KEY_PATH)
  consul acl auth-method create \
    -token $TEST_CONSUL_ROOT_TOKEN \
    -name $TEST_CONSUL_AUTH_METHOD_NAME \
    -type jwt \
    -description "JWT auth method for testing" \
    -namespace-rule-bind-namespace $TEST_SERVICE_NAMESPACE \
    -namespace-rule-selector "" \
    -config - < <(cat $TEST_CONSUL_AUTH_METHOD_CONFIG_PATH | envsubst)

  # create binding rule
  consul acl binding-rule create \
    -token $TEST_CONSUL_ROOT_TOKEN \
    -method=$TEST_CONSUL_AUTH_METHOD_NAME \
    -bind-name=$TEST_SERVICE_NAME \
    -bind-type=service \
    -selector=""

  echo "You can now mint new bearer JWTs and exchange them for Consul tokens:"
  echo "  secint mint -node $TEST_SERVICE_NAME -issuer $TEST_JWT_ISSUER -audience $TEST_JWT_AUDIENCE -priv-key $TEST_JWT_PROVIDER_PRIV_KEY_PATH > $TEST_BEARER_TOKEN_PATH"
  echo "  consul login -method=$TEST_CONSUL_AUTH_METHOD_NAME -bearer-token-file=$TEST_BEARER_TOKEN_PATH -token-sink-file=$TEST_CONSUL_TOKEN_PATH"
  echo "  consul acl token read -self -token-file=$TEST_CONSUL_TOKEN_PATH -meta"
}

main "$@"
