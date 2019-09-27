CONSUL_ENT_BINS="s3://hc-enterprise-binaries/consul"

function publish_release {
   # Arguments:
   #   $1 - Path to top level Consul source that contains the built release
   #   $2 - boolean whether to publish to git upstream
   #   $3 - boolean whether to publish to releases.hashicorp.com
   #
   # Returns:
   #   0 - success
   #   * - error

   if ! test -d "$1"
   then
      err "ERROR: '$1' is not a directory. publish_release must be called with the path to the top level source as the first argument'"
      return 1
   fi

   local sdir="$1"
   local pub_git="$2"
   local pub_hc_releases="$3"

   if test -z "${pub_git}"
   then
      pub_git=1
   fi

   if test -z "${pub_hc_releases}"
   then
      pub_hc_releases=1
   fi

   local vers="$(get_version ${sdir} true false)"
   if test $? -ne 0
   then
      err "Please specify a version (couldn't parse one from the source)."
      return 1
   fi

   verify_release_build "$1" "${vers}" || return 1

   status_stage "==> Confirming Git is clean"
   is_git_clean "$1" true || return 1

   status_stage "==> Confirming Git Changes"
   confirm_git_push_changes "$1" || return 1

   status_stage "==> Checking for blacklisted Git Remote"
   local remote=$(find_git_remote "${sdir}") || return 1
   git_remote_not_blacklisted "${sdir}" "${remote}" || return 1

   status_stage "==> Confirming Git Remote"
   confirm_git_remote "${sdir}" "${remote}" || return 1

   status_stage "==> Set Git Remote For External Repo"
   # set up variables in case we rename them in the future
   local external_shared_repo="https://github.com/hashicorp/consul-enterprise-shared.git"
   local external_shared_repo_remote="external_shared_repo"
   git remote add "${external_shared_repo_remote}" "${external_shared_repo}" || return 1

   # this should always pass due to the logic above being explicit but just sanity check
   status_stage "==> Checking for blacklisted Git Remote for Shared External Repo"
   git_remote_not_blacklisted "${sdir}" "${external_shared_repo_remote}" || return 1

   if is_set "${pub_git}"
   then
      status_stage "==> Pushing to Git"
      git_push_ref "$1" "" "${remote}" || return 1
      git_push_ref "$1" "v${vers}" "${remote}" || return 1
      git_push_ref "$1" "v${vers}" "${external_shared_repo_remote}" || return 1
   fi

   if is_set "${pub_hc_releases}"
   then
      status_stage "==> Publishing to releases.hashicorp.com"
      hashicorp_release "${sdir}/pkg/dist" || return 1
   fi

   return 0
}

function hashicorp_release {
   # Arguments:
   #   $1 - Path to directory containing all of the release artifacts
   #
   # Returns:
   #   0 - success
   #   * - failure
   #
   # Notes:
   #   Requires the CONSUL_AWS_ENT_ACCESS_KEY_ID, CONSUL_AWS_ENT_SECRET_ACCESS_KEY,
   #   CONSUL_AWS_OSS_ACCESS_KEY_ID and CONSUL_AWS_OSS_SECRET_ACCESS_KEY environment variables
   #   to be set

   if ! test -d "${1}/ent" -a -d "${1}/pro" -a -d "${1}/prem"
   then
      err "ERROR: One of the following directories under ${1} does not exist: ent, pro, prem"
      return 1
   fi

   # Discover the version being uploaded from the binary names
   local vers_full=$(basename $(find "${1}/ent" -name "${CONSUL_PKG_NAME}_*SHA256SUMS"))
   vers_full=${vers_full#${CONSUL_PKG_NAME}_}
   vers_full=${vers_full%_SHA256SUMS}
   vers=$(awk -F'+' '{print $1}' <<< "${vers_full}")

   # Set enterprise credentials
   export AWS_ACCESS_KEY_ID=${CONSUL_AWS_ENT_ACCESS_KEY_ID}
   export AWS_SECRET_ACCESS_KEY=${CONSUL_AWS_ENT_SECRET_ACCESS_KEY}

   # The ent binaries have a 30 minute temp license and will shut down if not given a regular
   # license before that. For that reason we can expose these enterprise binaries to the
   # public. Do not do the same with the other 2 binaries
   status "Uploading files for Enterprise version ${vers} to ${CONSUL_ENT_BINS}"
   aws s3 cp --acl public-read --recursive "${1}/ent" "${CONSUL_ENT_BINS}/ent/${vers}" || return 1
   status "Uploading files for Enterprise Pro version ${vers}"
   aws s3 cp --recursive "${1}/pro" "${CONSUL_ENT_BINS}/pro/${vers}" || return 1
   status "Uploading files for Enterprise Premium version ${vers}"
   aws s3 cp --recursive "${1}/prem" "${CONSUL_ENT_BINS}/prem/${vers}" || return 1

   # Set OSS credentials
   export AWS_ACCESS_KEY_ID=${CONSUL_AWS_OSS_ACCESS_KEY_ID}
   export AWS_SECRET_ACCESS_KEY=${CONSUL_AWS_OSS_SECRET_ACCESS_KEY}


   # Also push enterprise binaries to releases.hashicorp.com
   status_stage "===> Prepping ent binaries for public releases.hashicorp.com"

   # Verify ent release > 1.2.0 when we added 30 min licenses
   local higher_version=$(echo -e "${vers}\n1.2.0" | sort -rV | head -n 1)
   if [ "${higher_version}" != "${vers}" ]
   then
      err "ERROR: The release is not >1.2.0 and does not have a 30 min temp license!"
      return 1
   fi

   # Make a separate directory for the public releases to do renaming
   status "Making a copy of the ent binaries at ${1}/ent-public-releases"
   # Start with a clean directory in case the publish failed and we need to re-copy again.
   # If this isn't removed, the 1st iteration will recursively put the /ent/* contents
   # in /ent-public-releases but the 2nd time will put it in /ent-public-releases/ent resulting
   # in a bad checksum file with the extra /ent directory.
   rm -rf "${1}/ent-public-releases"
   cp -r "${1}/ent" "${1}/ent-public-releases"

   status "Find and rename ent binaries to satisfy hc-releases format"
   find "${1}/ent-public-releases" -type f -iname "consul-enterprise_*" |
      while IFS= read file_name; do
         mv $file_name $(echo $file_name | sed 's/consul-enterprise_/consul_/')
   done

   pushd "${1}/ent-public-releases"
   status "Removing checksum and signature files"
   rm *SHA256SUM*

   local ent_public_shasum_filename="consul_${vers_full}_SHA256SUMS"
   status "Regenerate new checksum and signature files"
   shasum_directory . "${ent_public_shasum_filename}"
   gpg_detach_sign "${ent_public_shasum_filename}"
   popd

   status "Uploading files for Enterprise version ${vers} to hc-releases"
   hc-releases upload "${1}/ent-public-releases" || return 1
   status "Publishing release on releases.hashicorp.com"
   hc-releases publish || return 1

   return 0
}

function extract_consul {
   extract_consul_local "${1}/ent" "$2"
   return $?
}
