#!/bin/bash
# Copyright (c) HashiCorp, Inc.
# SPDX-License-Identifier: MPL-2.0

set -euo pipefail

# generate-upgrade-tests.sh is a helper for invoking the upgrade-test-generator tool for
# different versions of Consul. The tool depends on a released version of Consul, so the
# tool takes care of checking out the correct version of Consul and generating upgrade tests
# for that version and ensuring those generated tests get placed in the correct path in the
# current Consul working directory.

# set this so we can locate the upgrade-test-generator tool.
SCRIPT_DIR="$(
    cd -- "$(dirname "$0")" >/dev/null 2>&1
    pwd -P
)"
UPGRADE_TEST_GENERATOR_DIR="${SCRIPT_DIR}/upgrade-test-generator"
UPGRADE_TEST_GENERATOR="go run ${UPGRADE_TEST_GENERATOR_DIR}/cmd/main.go"

function usage {
    cat <<EOF
Usage: generate-upgrade-tests.sh [--consulent] [--help] <version> [<target-dir>]

Options:
  -e, --consulent   Generate tests for Consul Enterprise. Consul OSS will be used when this flag is not set. [default: off].
  -h, --help  Prints help.
  
Arguments:
  version      (required) The version of Consul to generate tests. This must map to a release branch in the Consul repository, e.g. 1.10.x or 1.11.x.
  target-dir   (optional) Path to working directory where Consul is checked out. Defaults to current directory when not provided.
EOF
}

function main {
    local ent=false
    local version=""
    local target_dir=""
    local source_dir=""
    local remote=""
    local repository="consul"

    while [[ $# -gt 0 ]]; do
        case $1 in
        -e | --consulent)
            ent=true
            shift
            ;;
        -h | --help)
            usage
            exit 0
            ;;
        *)
            if [[ -z "${version}" ]]; then
                version=$1
                shift
            elif [[ -z "${target_dir}" ]]; then
                target_dir=$1
                shift
            elif [[ -z "${remote}" ]]; then
                remote=$1
                shift
            else
                echo "Error: Unknown argument: $1"
                echo
                usage
                exit 1
            fi
            ;;
        esac
    done

    if [[ -z "${version}" ]]; then
        echo "Error: version argument is required."
        echo
        usage
        exit 1
    fi

    if [[ -z "${target_dir}" ]]; then
        target_dir="."
    fi

    if [[ -z "${remote}" ]]; then
        remote=git@github.com:hashicorp
    fi

    if [[ "${ent}" == true ]]; then
        repository=consul-enterprise
    fi

    # for debugging
    # echo "ent=$ent"
    # echo "version=$version"
    # echo "target_dir=$target_dir"
    echo "repository=$repository"
    echo "remote=$remote"

    # Clone the consul source code of the selected version to a temporary directory
    source_dir=$(mktemp -d /tmp/consul-upgrade-test-generator.XXXX)
    # The default remote url is git@github.com:hashicorp/${repository}
    git clone --branch "release/${version}" --depth 2 "${remote}/${repository}" "${source_dir}"

    # Invoke the code generator
    $UPGRADE_TEST_GENERATOR -t TestServer -v "${version}" -d "${source_dir}" -o "${target_dir}"
}

main "$@"
