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
    consul \
    ; do
    if ! command -v "${program}" >/dev/null 2>&1; then
        die "Missing required program '${program}'. Please install this first on your PATH."
    fi
done

cd "$(dirname "$0")"

mkdir -p tmp

# NOTE: you'll need to configure auth0 appropriately to expose the custom claims
# via rules on your user
#
# - assign your user to a group named "engineering" in the claim "http://consul.internal/groups"
# - configure http://consul.internal/{first_name,last_name} for your user

if [[ ! -f .oidc-secrets.bash ]]; then
    die "missing .oidc-secrets.bash"
fi

if [[ ! -f signing.pem ]]; then
    die "missing signing.pem; download your OIDC signing key from Auth0 and save it to disk"
fi

source .oidc-secrets.bash
if [[ -z "${AUTH0_DISCOVERY_URL:-}" ]]; then
    die "AUTH0_DISCOVERY_URL env var is unset"
fi
if [[ -z "${AUTH0_CLIENT_ID:-}" ]]; then
    die "AUTH0_CLIENT_ID env var is unset"
fi
if [[ -z "${AUTH0_CLIENT_SECRET:-}" ]]; then
    die "AUTH0_CLIENT_SECRET env var is unset"
fi

cat > tmp/dev.hcl <<EOF
acl {
  enabled        = true
  default_policy = "deny"

  tokens {
    master = "root"
    agent  = "root"
  }
}
EOF

if ! consul info -token=root >/dev/null 2>&1 ; then
    die "consul not running; please run it as 'consul agent -dev -config-file tmp/dev.hcl"
fi

export CONSUL_HTTP_TOKEN="root"

if [[ -n "${NS:-}" ]]; then
    echo ">>> create namespace 'fake'"
    echo 'name = "fake"' | consul namespace write -

    if [[ "${NS:-}" = 'cross' ]]; then
        echo ">>> create namespace 'fake-boyer'"
        echo 'name = "fake-boyer"' | consul namespace write -
    fi
fi

extra_args=()
case "${NS:-}" in
    default)
        echo ">>> switch to namespace 'default'"
        export CONSUL_NAMESPACE="default"
        ;;
    fake)
        echo ">>> switch to namespace 'fake'"
        export CONSUL_NAMESPACE="fake"
        ;;
    cross)
        echo ">>> switch to namespace 'default'"
        export CONSUL_NAMESPACE="default"
        extra_args=(
          -namespace-rule-selector=''
          -namespace-rule-bind-namespace='fake-${value.last_name}'
        )
        ;;
    *)
        echo ">>> switch to NO namespace"
        unset CONSUL_NAMESPACE
        ;;
esac

signing_pem_json="$(cat signing.pem | jq -Rs .)"

claim_mappings=$(cat <<- EOM
    "ClaimMappings": {
        "http://consul.internal/int": "val_int",
        "http://consul.internal/float": "val_float",
        "http://consul.internal/bool": "val_bool",
        "http://consul.internal/first_name": "first_name",
        "http://consul.internal/last_name": "last_name"
    },
    "ListClaimMappings": {
        "http://consul.internal/groups": "groups"
    }
EOM
)

echo ">>> deleting any preexisting auth0 auth method"
consul acl auth-method delete -name=oidc || true
consul acl auth-method delete -name=jwt-static || true
consul acl auth-method delete -name=jwt-jwks || true
consul acl auth-method delete -name=jwt-oidc || true
echo

echo ">>> creating the oidc auth method"
cat <<EOF | consul acl auth-method create \
    -type=oidc \
    -name=oidc \
    -description=foobar \
    -display-name="EvilCorp SSO via Auth0" \
    -max-token-ttl=5m \
    ${extra_args[@]} \
    -config=-
{
  "VerboseOIDCLogging": true,
  "OIDCDiscoveryURL": "${AUTH0_DISCOVERY_URL}",
  "OIDCClientID": "${AUTH0_CLIENT_ID}",
  "OIDCClientSecret": "${AUTH0_CLIENT_SECRET}",
  "BoundAudiences": [
    "${AUTH0_CLIENT_ID}"
  ],
  "AllowedRedirectURIs": [
    "http://localhost:8550/oidc/callback",
    "http://localhost:8500/ui/oidc/callback"
  ],
  ${claim_mappings}
}
EOF
echo

echo ">>> creating the jwt-static auth method"
cat <<EOF | consul acl auth-method create \
    -type=jwt \
    -name=jwt-static \
    -description=foobar \
    -max-token-ttl=5m \
    ${extra_args[@]} \
    -config=-
{
  "JWTValidationPubKeys": [
    ${signing_pem_json}
  ],
  "BoundAudiences": [
    "${AUTH0_CLIENT_ID}"
  ],
  ${claim_mappings}
}
EOF
echo

echo ">>> creating the jwt-jwks auth method"
cat <<EOF | consul acl auth-method create \
    -type=jwt \
    -name=jwt-jwks \
    -description=foobar \
    -max-token-ttl=5m \
    ${extra_args[@]} \
    -config=-
{
  "JWKSURL": "${AUTH0_DISCOVERY_URL}.well-known/jwks.json",
  "BoundAudiences": [
    "${AUTH0_CLIENT_ID}"
  ],
  ${claim_mappings}
}
EOF
echo

echo ">>> creating the jwt-oidc auth method"
cat <<EOF | consul acl auth-method create \
    -type=jwt \
    -name=jwt-oidc \
    -description=foobar \
    -max-token-ttl=5m \
    ${extra_args[@]} \
    -config=-
{
  "OIDCDiscoveryURL": "${AUTH0_DISCOVERY_URL}",
  "BoundAudiences": [
    "${AUTH0_CLIENT_ID}"
  ],
  ${claim_mappings}
}
EOF
echo


echo ">>> creating the BindingRule of type=service in all methods"
for m in oidc jwt-static jwt-jwks jwt-oidc ; do
    consul acl binding-rule create \
        -method="$m" \
        -bind-type=service \
        -bind-name='auth0-${value.first_name}--${value.last_name}--${value.val_int}--${value.val_float}--${value.val_bool}' \
        -selector='engineering in list.groups'
    echo
done

echo ">>> (name=oidc) login"
rm -f out.oidc.token
consul login -type=oidc -method=oidc -token-sink-file=out.oidc.token
echo

echo ">>> (name=oidc) got token"
consul acl token read -self -token-file=out.oidc.token
echo

if [[ ! -f token.jwt ]]; then
    echo "missing token.jwt; look in your consul logs for a line that starts with:"
    echo
    echo "    agent.server.authmethod: OIDC provider response: name=auth0 type=oidc ID token=..."
    echo
    echo "and copy the 'token' value to a file named token.jwt to continue testing"
    exit 0
fi

for m in jwt-static jwt-jwks jwt-oidc ; do
    echo ">>> (name=${m}) login"
    rm -f "out.${m}.token"
    consul login -type=jwt -method="$m" \
        -token-sink-file="out.${m}.token" \
        -bearer-token-file=token.jwt
    echo

    echo ">>> (name=${m}) got token"
    consul acl token read -self -token-file="out.${m}.token"
    echo
done
