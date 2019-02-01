CONSUL_ENT_BINS="s3://hc-enterprise-binaries/consul"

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
   status "Uploading files for Enterprise version ${vers} to hc-releases"
   hc-releases upload "${1}/ent" || return 1
   status "Publishing release on releases.hashicorp.com"
   hc-releases publish || return 1

   return 0
}

function extract_consul {
   extract_consul_local "${1}/ent" "$2"
   return $?
}
