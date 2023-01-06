#!/bin/bash
##
## This script sets up an OIDC auth method. It should work with the learn
## guide that covers the topic in the context of using Auth0 as an OIDC
## provider:
##
##   https://learn.hashicorp.com/tutorials/consul/single-sign-on-auth0
##
## It assumes you are running a consul agent locally. Once you have setup
## the Auth0 components, you just need to export some settings for this
## script to work with it:
##
##   OIDC_DISCOVERY_URL - this is the "domain" setting for your app in Auth0. If not using Auth0, it's everything in front of ".well-known/openid-configuration" for your provider.
##   OIDC_CLIENT_ID - self-explanatory, can be found in the application settings page in Auth0.
##   OIDC_CLIENT_SECRET - self-explanatory, can be found in the application settings page in Auth0.
##
set -euo pipefail

TEST_CONSUL_ROOT_TOKEN="root"
TEST_CONSUL_AUTH_METHOD_NAME="oidc"
TEST_CONSUL_AUTH_METHOD_CONFIG_PATH="oidc-auth-method-config.json"

TEST_SERVICE_NAME="test-service"
TEST_SERVICE_NAMESPACE="testing"

TEST_CONSUL_TOKEN_PATH="oidc-test.consul.token"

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

  # create namespace
  echo "creating $TEST_SERVICE_NAMESPACE namespace"
  consul namespace create \
    -token $TEST_CONSUL_ROOT_TOKEN \
    -name $TEST_SERVICE_NAMESPACE

  # create auth method
  echo "creating $TEST_CONSUL_AUTH_METHOD_NAME auth method"
  consul acl auth-method create \
    -token $TEST_CONSUL_ROOT_TOKEN \
    -name $TEST_CONSUL_AUTH_METHOD_NAME \
    -type oidc \
    -description "OIDC auth method for testing" \
    -max-token-ttl=60m \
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

  echo "You can now login to Consul using the OIDC provider by:"
  echo "  consul login -method=$TEST_CONSUL_AUTH_METHOD_NAME -type=oidc -token-sink-file=$TEST_CONSUL_TOKEN_PATH"
  echo "  consul acl token read -self -token-file=$TEST_CONSUL_TOKEN_PATH -meta"
}

main "$@"
