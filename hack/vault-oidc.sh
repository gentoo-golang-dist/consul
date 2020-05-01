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
    vault \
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

if ! vault login root &>/dev/null ; then
    die "vault not running; please run it as 'vault server -dev -dev-root-token-id=root'"
fi

export VAULT_ADDR='http://127.0.0.1:8200'


echo ">>> creating the reader policy"
echo '
path "/secret/*" {
    capabilities = ["read", "list"]
}
' | vault policy write reader -



if [[ -z "$(vault auth list -format=json | jq '.[] | select(.type == "oidc") | .')" ]]; then
    echo ">>> enabling oidc"
    vault auth enable oidc || true
echo
fi

echo ">>> configure oidc auth method"
vault write auth/oidc/config \
    oidc_discovery_url="${AUTH0_DISCOVERY_URL}" \
    oidc_client_id="${AUTH0_CLIENT_ID}" \
    oidc_client_secret="${AUTH0_CLIENT_SECRET}" \
    default_role="reader"
echo

echo ">>> configure oidc role"

vault write auth/oidc/role/reader \
    bound_audiences="${AUTH0_CLIENT_ID}" \
    allowed_redirect_uris="http://localhost:8200/ui/vault/auth/oidc/oidc/callback" \
    allowed_redirect_uris="http://localhost:8250/oidc/callback" \
    user_claim="sub" \
    policies="reader"
echo

echo ">>> login"
vault login -method=oidc role=reader
echo

echo ">>> review"
vault token lookup
echo
