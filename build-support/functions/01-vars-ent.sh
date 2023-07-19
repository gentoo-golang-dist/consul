# default publish host is github.com - only really useful to use something else for testing
PUBLISH_GIT_HOST="${PUBLISH_GIT_HOST-github.com}"

# default publish repo is hashicorp/consul - useful to override for testing as well as in the enterprise repo
PUBLISH_GIT_REPO="${PUBLISH_GIT_REPO-hashicorp/consul-enterprise.git}"

# Override the OSS defaults - basically prevent pushing to consul-enterprise
if test "${PUBLISH_GIT_HOST}" == "github.com" -a "${PUBLISH_GIT_REPO}" == "hashicorp/consul.git"
then
   PUBLISH_GIT_REPO="hashicorp/consul-enterprise.git"
fi

CONSUL_PKG_NAME="consul-enterprise"

CONSUL_BINARY_TYPE="ent"