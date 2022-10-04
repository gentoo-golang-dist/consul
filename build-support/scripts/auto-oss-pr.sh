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
   
   -i | --individual             Get a revision list instead of
                                 a diff and process each revision
                                 individually. This will essentially
                                 cherry-pick the commits and filter
                                 down to just the OSS files in the
                                 process.

   -e | --edit                   When processing commits in individual
                                 mode this will force editing of all
                                 commit messages as they are happening            
   
   -h | --help                   Print this help text.
EOF
}

function err_usage {
   err "$1"
   err ""
   err "$(usage)"
}

function shouldProcess {
   local fname="$1"
   local extension="${fname##*\.}"
   
   if test "go" == "${extension}"
   then 
      return 0
   elif test "proto" == "${extension}"
   then
      return 0
   elif grep -q -c "test/integration/connect/envoy/" <<< "${fname}"
   then
      return 0
   elif grep -q -c "website/" <<< "${fname}"
   then
      return 0
   elif grep -q -c "ui-v2/" <<< "${fname}"
   then
      return 0
   fi
   
   err "File: ${fname} differs but is not Go or website source - will not process"
   return 1
}

function isEnterpriseFileContent {
   if grep -q -c "// +build consulent" <<< "$1"
   then
      return 0
   elif grep -q -c "// +build consulpro" <<< "$1"
   then
      return 0
   elif grep -q -c "// +build consulprem" <<< "$1"
   then
      return 0
   elif grep -q -c "//go:build consulent" <<< "$1"
   then
      return 0
   elif grep -q -c "//go:build consulpro" <<< "$1"
   then
      return 0
   elif grep -q -c "//go:build consulprem" <<< "$1"
   then
      return 0
   fi
   
   return 1
}

function isEnterpriseFilePath {
   if grep -q -c "test/integration/connect/envoy/case-ent" <<< "$1"
   then
      return 0
   fi
   
   return 1
}

function processFileCreationOrModification {
   local fname="$1"
   local gitRef="$2"
   local ddir="$3"
   local dryrun="$4"
   
   # need to get the file content from the newRef and copy it
   content=$(git show "${gitRef}:${fname}")
   if isEnterpriseFilePath "${fname}" || isEnterpriseFileContent "${content}"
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
}

function processFileRenamed {
   local originalName="$1"
   local newName="$2"
   local gitRef="$3"
   local ddir="$4"
   local dryrun="$5"
   
   content=$(git show "${gitRef}:${newName}")
   # if the original file path didn't indicate its ent nature then the new name shouldn't either
   # in that case the files content must indicate oss or ent
   if isEnterpriseFilePath "${originalName}" || isEnterpriseFileContent "${content}"
   then 
      debug "File: ${fname} is Consul Enterprise only - renamed to ${newName}"
   else
      status "File: ${fname} canonical location is in OSS - renaming to ${newName}"
      if ! is_set "${dryrun}"
      then
         mkdir -p "$(dirname "${ddir}/${newName}")"
         echo "${content}" > "${ddir}/${newName}"
         rm "${ddir}/${originalName}"
      fi
   fi
}

function processFileDeletion {
   local fname="$1"
   local gitRef="$2"
   local ddir="$3"
   local dryrun="$4"
   
   previousContent=$(git show "${gitRef}:${fname}")
   if isEnterpriseFilePath "${fname}" || isEnterpriseFileContent "${content}"
   then
      debug "File: ${fname} was Consul Enterprise only - deleted"
   else
      status "File: ${fname} canonical location was in OSS - deleting"
      if ! is_set "${dryrun}"
      then
         rm "${ddir}/${fname}"
      fi
   fi
}

function processGitDifference {
   local fmod="$1"
   local oldRef="$2"
   local newRef="$3"
   local ddir="$4"
   local dryrun="$5"
   
   # parse the diff status out of the line
   status=$(cut -c 1 <<< "${fmod}")
   # parse the filename out of the line
   fname=$(awk '{print $2}' <<< "${fmod}")
   
   if ! shouldProcess "${fname}"
   then
      return
   fi
   
   case "$status" in
      "A" | "M" )
         processFileCreationOrModification "${fname}" "${newRef}" "${ddir}" "${dryrun}"
         ;;
      "R" )
         newName=$(awk '{print $3}' <<< "${fmod}")
         processFileRenamed "${fname}" "${newName}" "${newRef}" "${ddir}" "${dryrun}"
         ;;
      "D" )
         processFileDeletion "${fname}" "${oldRef}" "${ddir}" "${dryrun}"
         ;;
      *)
         err "File: ${fname} has unknown git status ${status} - needs manual syncing"
         return 1
         ;;
   esac
   
   return 0
}

function copyFilteredChanges {
   local oldRef="$1"
   local newRef="$2"
   local ddir="$3"
   local dryrun="$4"
   
   diffContent=$(git diff --name-status ${oldRef} ${newRef} | grep -v "vendor/")
   
   if is_set "${BUILD_DEBUG}"
   then
      echo "Changes between ${oldRef} and ${newRef}:"
      echo "${diffContent}"
   fi
   
   local ret=0
   IFS=$'\n'
   for fmod in ${diffContent}
   do      
      if ! shouldProcess "${fmod}"
      then
         continue
      fi
      
      processGitDifference "${fmod}" "${oldRef}" "${newRef}" "${ddir}" "${dryrun}"
      if test $? -eq 1
      then
         ret=1
      fi
   done
   
   if ! is_set "${dryrun}"
   then
      pushd "${ddir}" > /dev/null
      git add -A
      git status
      popd > /dev/null
   fi
   
   return $ret
}

function processIndividualCommits {
   local oldRef="$1"
   local newRef="$2"
   local ddir="$3"
   local editMessages="$4"
   local dryrun="$5"
   local ossRef=""
   
   local gitCommitExtra=""
   if is_set "${editMessages}"
   then
      gitCommitExtra="-e"
   fi
   
   if ! is_set "${dryrun}"
   then
      pushd "${ddir}" > /dev/null
      ossRef="$(git rev-parse HEAD)"
      popd > /dev/null
   fi
   
   lastRef="${oldRef}"
   # --reverse:      process older commits first
   # --first-parent: this essentially will lump all commits that were part of a merge together
   #                 and prevent us from ending up with weird diffs that cause issues
   #
   # ${newRef} ^${oldRef} means to process all commits included in the lineage of newRef but not
   # those in the lineage of oldRef. Assuming oldRef is in the lineage of newRef this just filters
   # things down to those commits after oldRef up until and including newRef
   for ref in $(git rev-list --reverse --first-parent "${newRef}" "^${oldRef}")
   do
      debug "Processing git revision: ${ref}"
      commitMessage="$(git log --format=%B --max-count=1 ${ref})"
      if ! copyFilteredChanges "${lastRef}" "${ref}" "${ddir}" "${dryrun}"
      then
         err "Failed to completely apply changes between ${lastRef} and ${ref} to the OSS directory - rolling back all changes"
         if ! is_set "${dryrun}"
         then
            pushd "${ddir}" > /dev/null
            git reset --hard "${ossRef}"
            popd > /dev/null
         fi
      else
         if ! is_set "${dryrun}"
         then
            pushd "${ddir}" > /dev/null
            if test -n "$(git status -s)"
            then
               debug "Commiting changes in the OSS repo"
               # only add a commit if it would not be empty
               debug_run git commit ${gitCommitExtra} -m "${commitMessage}"
            else 
               debug "Commit ${ref} didn't change any OSS files" 
            fi
            popd > /dev/null
         fi
      fi
      
      lastRef="${ref}"
   done
}

function main {
   declare sdir="${SOURCE_DIR}"
   declare ddir=""
   declare localBranch="HEAD"
   declare branch="origin/master"
   declare dryrun=0
   declare commit=""
   declare individual=0
   declare editCommitMessages=0
   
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
         -i | --individual)
            individual=1
            shift
            ;;
         -e | --edit)
            editCommitMessages=1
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
      copyFilteredChanges "${parentCommit}" "${commit}" "${ddir}" "${dryrun}"
   else
      if is_set "${individual}"
      then
         processIndividualCommits "${branch}" "${localBranch}" "${ddir}" "${editCommitMessages}" "${dryrun}"
      else
         copyFilteredChanges "${branch}" "${localBranch}" "${ddir}" "${dryrun}"
      fi
   fi
   
   return 0
}

main "$@"
exit $?
