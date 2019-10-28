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
   
   while test $# -gt 0
   do
      case "$1" in
         -h | --help )
            usage
            return 0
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
   for fname in $(git diff --name-only ${localBranch} ${branch})
   do
      if ! test "go" == "${fname##*\.}"
      then
         err "File: ${fname} differs but is not Go source - will not process"
         continue
      fi
      
      if test -f "${fname}"
      then   
         if grep -q -c "// +build consulent" "${fname}"
         then
            debug "File: ${fname} is Consul Enterprise only - updated"
         else
            status "File: ${fname} canonical location is in OSS - updating"
            cp "${fname}" "${ddir}/${fname}"
         fi
      else
         if test -f "${ddir}/${fname}"
         then
            status "File: ${fname} canonical location is in OSS - deleting"
            rm "${ddir}/${fname}"
         else
            debug "File: ${fname} is Consul Enterprise only - deleted"
         fi
      fi
   done
  
   popd > /dev/null
   pushd "$ddir" > /dev/null
   git add -A
   git status
   popd > /dev/null
   
   return 0
}

main "$@"
exit $?