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
    jq \
    kubectl \
    minikube \
    consul \
    ; do
    if ! command -v "${program}" >/dev/null 2>&1; then
        die "Missing required program '${program}'. Please install this first on your PATH."
    fi
done

# checking for program versions
read kubectl_major kubectl_minor < <(kubectl version -o json --client | jq -r '.clientVersion | (.major + " " + .minor)')
if (( kubectl_major > 1 )); then
    :
elif (( kubectl_major == 1 && kubectl_minor >= 14 )); then
    :
else
    die "kubectl version needs to be >= 1.14"
fi
# if grep -q dev < <(consul version | head -n 1); then
#     :
# else
#     die "consul version needs to be built from dev"
# fi

if ! minikube status >/dev/null 2>&1 ; then
    die "minikube is not running; please run it as something like 'minikube start --memory=4096'"
fi

cd "$(dirname "$0")"
mkdir -p tmp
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
echo ">>> switching to minikube kubectl context"
kubectl config use-context minikube

# extract connectivity data from the kubeconfig
host="$(kubectl config view -o jsonpath='{.clusters[?(@.name == "minikube")].cluster.server}')"
ca_file="$(kubectl config view -o jsonpath='{.clusters[?(@.name == "minikube")].cluster.certificate-authority}')"
echo ">>> creating RBAC entities for consul server"
cat <<EOF | kubectl apply -f -
---
kind: ClusterRoleBinding
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: review-tokens
  namespace: default
subjects:
- kind: ServiceAccount
  name: consul-auth-method
  namespace: default
roleRef:
  kind: ClusterRole
  name: system:auth-delegator
  apiGroup: rbac.authorization.k8s.io
---
kind: ClusterRole
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: service-account-getter
  namespace: default
rules:
- apiGroups: [""]
  resources: ["serviceaccounts"]
  verbs: ["get"]
---
kind: ClusterRoleBinding
apiVersion: rbac.authorization.k8s.io/v1
metadata:
  name: get-service-accounts
  namespace: default
subjects:
- kind: ServiceAccount
  name: consul-auth-method
  namespace: default
roleRef:
  kind: ClusterRole
  name: service-account-getter
  apiGroup: rbac.authorization.k8s.io
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: consul-auth-method
EOF

# kubectl delete -f tmp/k8s-auth-method-token-sa.yml
# exit 0

# extract the JWT from the service account
secret_name="$(kubectl get sa consul-auth-method -o jsonpath='{.secrets[0].name}')"
jwt="$(kubectl get secret "${secret_name}" -o go-template='{{ .data.token | base64decode }}')"
export CONSUL_HTTP_TOKEN="root"
echo ">>> deleting any preexisting minikube auth method"
consul acl auth-method delete -name=minikube
echo
cp -f "${ca_file}" tmp/minikube-ca.data
echo "${jwt}" > tmp/minikube-jwt.data
auth_method_extra_args=()
if [[ "$(consul acl auth-method create -h 2>&1 | grep "max-token-ttl" | wc -l)" == "1" ]]; then
    auth_method_extra_args+=("-max-token-ttl=1m")
fi
echo ">>> creating the minikube auth method"
consul acl auth-method create \
    -type=kubernetes \
    -name=minikube \
    -token-locality=global \
    -max-token-ttl=1m \
    ${auth_method_extra_args[@]} \
    -kubernetes-host="${host}" \
    -kubernetes-ca-cert=@"${ca_file}" \
    -kubernetes-service-account-jwt="${jwt}"
# "MaxTokenTTL": "1m",
echo
echo ">>> creating the minikube BindingRule of type=service"
consul acl binding-rule create \
    -method=minikube \
    -bind-type=service \
    -bind-name='k8s-${serviceaccount.name}' \
    -selector="serviceaccount.namespace==default"
    # -role-name="k8s-{{ serviceaccount.name }}" \
echo
echo ">>> creating the minikube BindingRule of type=role"
consul acl binding-rule create \
    -method=minikube \
    -bind-type=role \
    -bind-name='vault'
echo
unset CONSUL_HTTP_TOKEN
# create workload service account
# if ! kubectl get sa demo >/dev/null 2>&1; then
    # kubectl create sa demo
# fi
echo ">>> creating the 'demo' workload service account (with an override for 'actual')"
cat > tmp/k8s-demo-sa.yml <<EOF
---
apiVersion: v1
kind: ServiceAccount
metadata:
  annotations:
    consul.hashicorp.com/service-name: actual
  name: demo
EOF
kubectl apply -f tmp/k8s-demo-sa.yml
demo_secret_name="$(kubectl get sa demo -o jsonpath='{.secrets[0].name}')"
demo_jwt="$(kubectl get secret "${demo_secret_name}" -o go-template='{{ .data.token | base64decode }}')"
echo
echo -n "${demo_jwt}" > tmp/minikube-demo.k8s.token
echo ">>> using Login to create a Token"
consul login \
    -method=minikube \
    -bearer-token-file=tmp/minikube-demo.k8s.token \
    -token-sink-file=tmp/minikube-demo.consul.token \
    -meta="pod=default/coredns-86c58d9df4-4z7ch"
echo
token="$(cat tmp/minikube-demo.consul.token)"
# export CONSUL_HTTP_TOKEN="${token}"
export CONSUL_HTTP_TOKEN_FILE='tmp/minikube-demo.consul.token'
echo ">>> examining the token freshly created"
consul acl token read -self
echo
echo ">>> use the token to register the service"
consul services register -port=9999 -name=k8s-actual
exit 0
echo ">>> use the token to deregister the service"
consul services deregister -id=k8s-actual
echo
exit 0
unset CONSUL_HTTP_TOKEN
echo ">>> destroy our token"
consul logout
echo $?
