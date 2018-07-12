function build_consul_release {
   status_stage "===> Building Consul Enterprise"
   GOTAGS="ent" build_consul "$1" "ent" "$2" || return 1
   status_stage "===> Building Consul Enterprise Pro"
   GOTAGS="ent pro" build_consul "$1" "pro" "$2" || return 1
   status_stage "===> Building Consul Enterprise Premium"
   GOTAGS="ent prem" build_consul "$1" "prem" "$2" || return 1
}

function package_release {
   status_stage "===> Packaging release for Enterprise"
   package_release_one "$1" "$2" "ent" || return 1
   status_stage "===> Packaging release for Enterprise Pro"
   package_release_one "$1" "${2/+ent/+pro}" "pro" || return 1
   status_stage "===> Packaging release for Enterprise Premium"
   package_release_one "$1" "${2/+ent/+prem}" "prem" || return 1
   return 0
}

function shasum_release {
   # Arguments:
   #   $1 - Path to the dist directory
   #   $2 - Version of the release
   #
   # Returns:
   #   0 - success
   #   * - failure
   
   local sdir="$1"
   local vers="$2"
   
   if ! test -d "$1"
   then
      err "ERROR: sign_release requires a path to the dist dir as the first argument"
      return 1
   fi
   
   if test -z "${vers}"
   then
      err "ERROR: sign_release requires a version to be specified as the second argument"
      return 1
   fi
   
   local hfile="${CONSUL_PKG_NAME}_${vers}_SHA256SUMS"
   
   status_stage "===> Generating hashes for Enterprise"
   shasum_directory "${sdir}/ent" "${sdir}/ent/${hfile}" || return 1
   status_stage "===> Generating hashes for Enterprise Pro"
   shasum_directory "${sdir}/pro" "${sdir}/pro/${hfile/+ent/+pro}" || return 1
   status_stage "===> Generating hashes for Enterprise Premium"
   shasum_directory "${sdir}/prem" "${sdir}/prem/${hfile/+ent/+prem}" || return 1
   return 0
}

function sign_release {
   # Arguments:
   #   $1 - Path to distribution directory
   #   $2 - Version
   #   $2 - Alternative GPG key to use for signing
   #
   # Returns:
   #   0 - success
   #   * - failure
   
   local sdir="$1"
   local vers="$2"
   
   if ! test -d "${sdir}"
   then
      err "ERROR: sign_release requires a path to the dist dir as the first argument"
      return 1
   fi
   
   if test -z "${vers}"
   then
      err "ERROR: sign_release requires a version to be specified as the second argument"
      return 1
   fi
   
   local hfile="${CONSUL_PKG_NAME}_${vers}_SHA256SUMS"
   
   status_stage "==> Signing ${hfile} for Enterprise"
   gpg_detach_sign "${1}/ent/${hfile}" "$3" || return 1
   status_stage "==> Signing ${hfile/+ent/+pro} for Enterprise Pro"
   gpg_detach_sign "${1}/pro/${hfile/+ent/+pro}" "$3" || return 1
   status_stage "==> Signing ${hfile/+ent/+prem} for Enterprise Premium"
   gpg_detach_sign "${1}/prem/${hfile/+ent/+prem}" "$3" || return 1
   return 0
}

function check_release {
   # Arguments:
   #   $1 - Path to the release files
   #   $2 - Version to expect
   #   $3 - boolean whether to expect the signature file
   #
   # Returns:
   #   0 - success
   #   * - failure
   
   local ddir="$1"
   
   check_release_one "${ddir}/ent" "$2" "$3" "Enterprise" || return 1
   check_release_one "${ddir}/pro" "${2/+ent/+pro}" "$3" "Enterprise Pro" || return 1
   check_release_one "${ddir}/prem" "${2/+ent/+prem}" "$3" "Enterprise Premium" || return 1
}
