#!/usr/bin/env bash
set -eo pipefail

# colorized status prompt
function status {
    tput setaf 4
    echo "$@"
    tput sgr0
}

# colorized stage prompt
function stage {
    tput setaf 2
    echo "$@"
    tput sgr0
}

# colorized error prompt
function error {
    tput setaf 1
    echo "$@"
    tput sgr0
}

# init makes some assertions about the environment and sets some shared
# variables before starting the script.
function init {
  stage "==> ✅ Running pre-checks..."
  # Basic configuration
  if ! command -v jq > /dev/null 2>&1; then
    error "This script requires jq to work properly."
    exit 1
  fi

  # Check we have a GitHub token for API calls
  if [ -z "$HC_GITHUB_TEAM_CONSUL_CORE_GITHUB_TOKEN" ]; then
    error "Missing HC_GITHUB_TEAM_CONSUL_CORE_GITHUB_TOKEN"
    exit 1
  fi

  # Check variables from CircleCI
  if [ -z "$CIRCLE_PROJECT_REPONAME" ]; then
    error "Missing CIRCLE_PROJECT_REPONAME"
    exit 1
  fi

  if [ -z "$CIRCLECI_API_TOKEN" ]; then
    error "Missing CIRCLECI_API_TOKEN"
    exit 1
  fi

  if [ -z "$CIRCLE_SHA1" ]; then
    error "Missing CIRCLE_SHA1"
    exit 1
  fi

  if [ -z "$S3_ARTIFACT_BUCKET_CLOUD" ]; then
    error "Missing S3_ARTIFACT_BUCKET_CLOUD"
    exit 1
  fi

  if [ -z "$CONSUL_ZIPFILE_NAME" ]; then
    error "Missing CONSUL_ZIPFILE_NAME"
    exit 1
  fi
}

# Updates HCS environment metadata in .circleci/env.template
function updateHCSMetadata {
  stage "==> ⬆️ Updating HCS integration environment metadata"

  # install circleci-cli from hashicorp/cloud-makefiles
  git clone git@github.com:hashicorp/cloud-makefiles.git
  pushd cloud-makefiles
  make PREFIX="$HOME/bin" JUST=circleci tools/install
  popd

  # clone cloud-consul-host-manager
  git clone git@github.com:hashicorp/cloud-consul-host-manager.git
  pushd cloud-consul-host-manager

  # We use the consul-enterprise-nightly branch as a way to ad-hoc trigger jobs. This branch will always be
  # for this use case and will never be merged back into master with changes.
  git checkout consul-enterprise-nightly
  git merge -X theirs origin/master --no-edit # pull in cloud-consul-host-manager@master
  make makefiles/init # init submodules
  make circleci/config
  # if there are git changes, we commit them and update the circleci config file
  if ! git diff --quiet; then
    git commit -a -m "updating circleci config"
  fi

  # need this expansion because CircleCI uses ~/project and  the tilde is treated as a string if passed into the subshell
  # script is from the base directory
  CIRCLE_WORKING_DIRECTORY="${CIRCLE_WORKING_DIRECTORY/#\~/$HOME}"
  CONSUL_VERSION=$("${CIRCLE_WORKING_DIRECTORY}/build-support/scripts/version.sh")
  # strip +ent from the consul-enterprise version and set as env var
  export CONSUL_VERSION=${CONSUL_VERSION%+ent}

  # export CONSUL_S3_BUCKET_PATH
  export CONSUL_S3_BUCKET_PATH="s3://${S3_ARTIFACT_BUCKET_CLOUD}"
  export CONSUL_ZIPFILE_NAME=${CONSUL_ZIPFILE_NAME}

  # set HCS_INITIAL_CONSUL_VERSION
  export HCS_INITIAL_CONSUL_VERSION="${CONSUL_VERSION}-unreleased"

  # assumption is .circleci/env.template exists
  envsubst < .circleci/env.template > .circleci/env
  cat .circleci/env

  # update terraform min_consul_version
  # ex: min_consul_version       = "1.2.3-unreleased"
  sed -E 's/(min_consul_version\s*=\s*)("[^"]*")/\1"'"${HCS_INITIAL_CONSUL_VERSION}"'"/' .circleci/terraform/hcs.tf

  # if there are git changes, we push the new consul-enterprise commit metadata
  if ! git diff --quiet; then
    git add .circleci/env
    git add .circleci/terraform/hcs.tf
    git commit -m "Adding env metadata for consul-enterprise commit ${CIRCLE_SHA1}"
  else
    echo "No changes in consul-enterprise to commit"
    exit 0
  fi

  git push origin consul-enterprise-nightly
  export CLOUD_CONSUL_HOST_MANAGER_COMMIT=$(git rev-parse HEAD)
  popd
}

# gets HCS Pipeline URL from the recent builds endpoint for the 'cloud-consul-host-manager/consul-enterprise-nightly' branch
function getHCSPipelineURL {
  stage "===> Getting HCS Pipeline URL"

  sleep 10 # wait for GitHub commit to get to GitHub
  CIRCLE_ENDPOINT="https://circleci.com/api/v1.1/project/github/hashicorp/cloud-consul-host-manager/tree/consul-enterprise-nightly?shallow=true&limit=10"

  timeout=0
  HCS_CIRCLECI_WORKFLOW_ID=""

  # loop until we find the CircleCI workflow of the cloud-consul-host-manager run or timeout after 1 min
  until curl -s -u "$CIRCLECI_API_TOKEN:" "$CIRCLE_ENDPOINT" | jq -e -r "[.[] | select(.vcs_revision==\"${CLOUD_CONSUL_HOST_MANAGER_COMMIT}\")][0].workflows.workflow_id" > /dev/null; do
    echo -n "."

    if [ "$timeout" -eq 60 ]; then
      error "Timed out waiting 1 minute for CircleCI workflow to start"
      exit 1
    fi
    timeout=$((timeout + 5))
    sleep 5
  done

  HCS_CIRCLECI_WORKFLOW_ID=$(curl -s -u "$CIRCLECI_API_TOKEN:" "$CIRCLE_ENDPOINT" | jq -r "[.[] | select(.vcs_revision==\"${CLOUD_CONSUL_HOST_MANAGER_COMMIT}\")][0].workflows.workflow_id")
  status "HCS Cluster Creation Pipeline Started: https://circleci.com/workflow-run/${HCS_CIRCLECI_WORKFLOW_ID}"
}

function main {
  init
  updateHCSMetadata
  getHCSPipelineURL
}

main
