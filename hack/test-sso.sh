#!/bin/bash

set -euo pipefail

cd "$(dirname "$(dirname "$0")")"

echo "================== go-sso library =================="
set -x
go test ./internal/go-sso/...
set +x
echo

echo "================== OSS =================="
set -x
go test ./agent/consul/authmethod/...
go test ./agent/structs -run '.*(OIDC|oidc|JWT|jwt)'
go test ./agent/consul -run '.*(OIDC|oidc|JWT|jwt)'
go test ./agent -run '.*(OIDC|oidc|JWT|jwt)'
go test ./command/login/...
set +x
echo

echo "================== ENT:pro ================="
## tests are commented out if they are not expected to pass for pro
set -x
go test -tags consulent,consulpro ./agent/consul/authmethod/...
go test -tags consulent,consulpro ./agent/structs -run '.*(OIDC|oidc|JWT|jwt)'
# go test -tags consulent,consulpro ./agent/consul -run '.*(OIDC|oidc|JWT|jwt)'
go test -tags consulent,consulpro ./agent -run '.*(OIDC|oidc|JWT|jwt)'
# go test -tags consulent,consulpro ./command/login/...
set +x
echo

echo "================== ENT:prem ================="
set -x
go test -tags consulent,consulprem ./agent/consul/authmethod/...
go test -tags consulent,consulprem ./agent/structs -run '.*(OIDC|oidc|JWT|jwt)'
go test -tags consulent,consulprem ./agent/consul -run '.*(OIDC|oidc|JWT|jwt)'
go test -tags consulent,consulprem ./agent -run '.*(OIDC|oidc|JWT|jwt)'
go test -tags consulent,consulprem ./command/login/...
set +x
