#!/bin/bash
SCRIPT_NAME="$(basename ${BASH_SOURCE[0]})"
pushd $(dirname ${BASH_SOURCE[0]}) > /dev/null
SCRIPT_DIR=$(pwd)
pushd ../.. > /dev/null
SOURCE_DIR=$(pwd)
popd > /dev/null
pushd ../functions > /dev/null
FN_DIR=$(pwd)
popd > /dev/null
popd > /dev/null

source "${SCRIPT_DIR}/functions.sh"

function usage {
cat <<-EOF
Usage: ${SCRIPT_NAME} [<options ...>] <oss-destination-dir>

Description:
   This script will diff the current source with an upstream
   branch, detect which changes should live in OSS and will
   then copy those to the OSS destination directory of your
   choice. You should still review those changes prior to
   committing and ensure they are what you want as this
   tool isn't perfect.

Options:n
                       
   -s | --source      DIR        Path to source to process.
                                 Defaults to "${SOURCE_DIR}"
   
   -b | --branch      BRANCH     Branch to diff against.
                                 Defaults to origin/master
                                 
   -r | --ref         GITREF     Local Git Ref to compare.
                                 Defaults to HEAD.
                                 
   -d | --dry-run                Do not copy anything. Just
                                 print what would be done.
                                 
   -c | --commit      COMMIT     Just process a single commit.                                 
   
   -h | --help                   Print this help text.
EOF
}

function err_usage {
   err "$1"
   err ""
   err "$(usage)"
}

function main {
   declare sdir="${SOURCE_DIR}"
   declare ddir=""
   declare localBranch="HEAD"
   declare branch="origin/master"
   declare dryrun=0
   declare commit=""
   
   while test $# -gt 0
   do
      case "$1" in
         -h | --help )
            usage
            return 0
            ;;
         -d | --dry-run)
            dryrun=1
            shift
            ;;
         -c | --commit )
            if test -z "$2"
            then
               err_usage "ERROR: option -c/--commit requires an argument"
               return 1
            fi
            commit="$2"
            shift 2
            ;;
         -s | --source )
            if test -z "$2"
            then
               err_usage "ERROR: option -s/--source requires an argument"
               return 1
            fi
            
            if ! test -d "$2"
            then
               err_usage "ERROR: '$2' is not a directory and not suitable for the value of -s/--source"
               return 1
            fi
            
            sdir="$2"
            shift 2
            ;;
         -b | --branch )
            if test -z "$2"
            then
               err_usage "ERROR: option -b/--branch requires an argument"
               return 1
            fi
            
            branch="$2"
            shift 2
            ;;
         -r | --ref )
            if test -z "$2"
            then
               err_usage "ERROR: option -r/--ref requires an argument"
               return 1
            fi
            
            localBranch="$2"
            shift 2
            ;;
         * )
            if test -z "$ddir"
            then
               if ! test -d "$1"
               then
                  err_usage "ERROR: '$1' is not a directory and not suitable for the OSS destination"
                  return 1
               fi
               ddir="$1"
               shift
            else
               err_usage "ERR
               OR: Only one position argument is allowed."
               return 1
            fi
            ;;
      esac
   done
   
   if test -z "$ddir"
   then
      err_usage "ERROR: No destination OSS directory specified"
      return 1
   fi
   
   pushd "$sdir" > /dev/null
   
   
   declare diffContent=""
   if test -n "${commit}"
   then
      parentCommit=$(git rev-list --parents -n 1 ${commit} | cut -d " " -f 2)
      diffContent=$(git diff --name-status ${parentCommit} ${commit} | grep -v "vendor/")
   else
      diffContent=$(git diff --name-status ${branch} ${localBranch})
      commit="${localBranch}"
   fi
   
   if is_set "${BUILD_DEBUG}"
   then
      echo "$diffContent"
   fi
   
   IFS=$'\n'
   for fmod in ${diffContent}
   do
      status=$(cut -c 1 <<< "${fmod}")
      fname=$(awk '{print $2}' <<< "${fmod}" )
      
      if ! test "go" == "${fname##*\.}" -o "proto" == "${fname##*\.}" && ! grep -q -c "website/" <<< "${fname}" && ! grep -q -c "ui-v2/" <<< "${fname}"
      then
         err "File: ${fname} differs but is not Go or website source - will not process"
         continue
      fi
      
      case "$status" in
         "A" | "M" )
            content=$(git show "${commit}:${fname}")
            if grep -q -c "// +build consulent" <<< "${content}"
            then 
               debug "File: ${fname} is Consul Enterprise only - updating"
            else
               status "File: ${fname} canonical location is in OSS - updating"
               if ! is_set "${dryrun}"
               then
                  mkdir -p "$(dirname "${ddir}/${fname}")"
                  echo "${content}" > "${ddir}/${fname}"
               fi
            fi
            ;;
         "R" )
            renamed=$(awk '{print $3}' <<< "${fmod}")
            content=$(git show "${commit}:${renamed}")
            if grep -q -c "// +build consulent" <<< "${content}"
            then 
               debug "File: ${fname} is Consul Enterprise only - renamed to ${renamed}"
            else
               status "File: ${fname} canonical location is in OSS - renaming to ${renamed}"
               if ! is_set "${dryrun}"
               then
                  mkdir -p "$(dirname "${ddir}/${renamed}")"
                  echo "${content}" > "${ddir}/${renamed}"
                  rm "${ddir}/${fname}"
               fi
            fi
            ;;
         "D" )
            previousContent=$(git show "${commit}:${fname}")
            if grep -q -c "// +build consulent" <<< "${content}"
            then
               debug "File: ${fname} was Consul Enterprise only - deleted"
            else
               status "File: ${fname} canonical location was in OSS - deleting"
               if ! is_set "${dryrun}"
               then
                  rm "${ddir}/${fname}"
               fi
            fi
            ;;
         *)
            err "File: ${fname} has unknown git status ${status} - needs manual syncing"
            continue
            ;;
      esac
   done
  
   popd > /dev/null
   if ! is_set "${dryrun}"
   then 
      pushd "$ddir" > /dev/null
      git add -A
      git status
      popd > /dev/null
   fi
   
   return 0
}

main "$@"
exit $?
