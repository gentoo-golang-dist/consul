function set_release_mode {
   # Arguments:
   #   $1 - Path to top level Consul source
   #   $2 - The version of the release
   #   $3 - The release date
   #   $4 - The pre-release version
   #
   #
   # Returns:
   #   0 - success
   #   * - error

   if ! test -d "$1"
   then
      err "ERROR: '$1' is not a directory. set_release_mode must be called with the path to a git repo as the first argument"
      return 1
   fi

   if test -z "$2"
   then
      err "ERROR: The version specified was empty"
      return 1
   fi

   local sdir="$1"
   local vers="$2"
   local rel_date="$(date +"%B %d, %Y")"

   if test -n "$3"
   then
      rel_date="$3"
   fi

   local changelog_vers="${vers}"
   if test -n "$4"
   then
      changelog_vers="${vers}-$4"
   fi

   status_stage "==> Updating CHANGELOG.md with release info: ${changelog_vers} (${rel_date})"
   set_changelog_version "${sdir}" "${changelog_vers}" "${rel_date}" || return 1

   local ret=0
   status_stage "==> Updating version/version.go"
   update_version "${sdir}/version/version.go" "${vers}" "$4" || ret=1

   status_stage "==> Updating version/version_ent.go"
   update_version "${sdir}/version/version_ent.go" "${vers}+ent" "$4" || ret = 1

   if test ${ret} -ne 0
   then
      git checkout "${sdir}/version/version.go"
      git checkout "${sdir}/version/version_ent.go"
      unset_changelog_version "${sdir}"
      return 1
   fi

   return 0
}

function set_dev_mode {
   # Arguments:
   #   $1 - Path to top level Consul source
   #
   # Returns:
   #   0 - success
   #   * - error

   if ! test -d "$1"
   then
      err "ERROR: '$1' is not a directory. set_dev_mode must be called with the path to a git repo as the first argument'"
      return 1
   fi

   local sdir="$1"
   local vers="$(parse_version "${sdir}" false false)"

   status_stage "==> Setting VersionPreRelease back to 'dev'"
   update_version "${sdir}/version/version.go" "${vers}" dev || return 1
   update_version "${sdir}/version/version_ent.go" "${vers}" dev || return 1

   status_stage "==> Adding new UNRELEASED label in CHANGELOG.md"
   add_unreleased_to_changelog "${sdir}" || return 1

   return 0
}

function git_remote_not_blacklisted {
   # Arguments:
   #   $1 - path to the repo
   #   $2 - the remote name
   #
   # Returns:
   #   0 - not blacklisted
   #   * - blacklisted

   if ! test -d "$1"
   then
      err "ERROR: '$1' is not a directory. git_remote_not_blacklisted must be called with the pat to a git repo as the first argument"
      return 1
   fi

   if test -z "$2"
   then
      err "ERROR: git_remote_not_blacklisted requires 2 arguments 'source dir' and 'remote name'"
      return 1
   fi

   local url=$(git_remote_url "$1" "$2")
   local normalized=$(normalize_git_url "${url}")

   if (test "${normalized}" != "github.com:hashicorp/consul-enterprise") || (test "${normalized}" != "github.com:hashicorp/consul-enterprise-shared")
   then
      err "ERROR: We can only push to either consul-enterprise or consul-enterprise-shared."
      return 1
   fi

   return 0
}