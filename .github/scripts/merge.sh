#!/usr/bin/env bash
set -euo pipefail

# Configure Git
git config --global user.email "github-team-consul-core@hashicorp.com"
git config --global user.name "github-team-consul-core"
# Fetch branches from ENT
git fetch origin
BRANCH=${1}

echo "BRANCH to merge is $BRANCH"
git checkout "${BRANCH}"

# checkout oss
git remote add oss-remote https://github.com/hashicorp/consul.git
git fetch oss-remote

# Merge oss/${BRANCH} into ent/${BRANCH}
git_merge_branch="${2}"
git checkout -b "${git_merge_branch}"
latest_oss_commit="$(git rev-parse --short oss-remote/${BRANCH})"
echo "Trying to merge the latest oss commit - ${latest_oss_commit} from oss/${BRANCH} into ent/${BRANCH}"
if ! errors=$(git merge -m "Merge Consul OSS branch '${BRANCH}' at commit ${latest_oss_commit}" "${latest_oss_commit}"); then
  # Try to auto resolve conflicts in agent/uiserver/bindata_assetfs.go, version/version.go, and go.sum
  conflicts=$(git diff --name-only --diff-filter=U)
  printf "Found conflicts:\n${conflicts}\n"
  # try to resolve bindata
  if echo "$conflicts" | grep -q agent/*/bindata_assetfs.go; then
    # check if it was before bindata was moved to agent/uiserver
    if test -f "agent/uiserver/bindata_assetfs.go"; then
      echo "Checking out ent agent/uiserver/bindata_assetfs.go..."
      git checkout --ours agent/uiserver/bindata_assetfs.go
      git add agent/uiserver/bindata_assetfs.go
    else
      echo "Checking out ent agent/bindata_assetfs.go..."
      git checkout --ours agent/bindata_assetfs.go
      git add agent/bindata_assetfs.go
    fi
  fi

  # resolve version/version.go by taking oss
  if echo "$conflicts" | grep -q version/version.go; then
    echo "Checking out oss version/version.go..."
    git checkout --theirs version/version.go
    git add version/version.go
  fi

  # If we can commit all the changes without conflict, we have resolved everything automatically
  if ! git commit --no-edit; then
    echo "Merge failed, creating a draft PR"
    git merge --abort
    git clean -xfd
    git fetch oss-remote
    git checkout "${OSS_BRANCH}"
    git checkout -b "${OSS_LOCAL_BRANCH}"
    git push -f --set-upstream origin "${OSS_LOCAL_BRANCH}"
    prbody=$(cat << EOF
[${BASE_BRANCH/oss\/release\//}] CE to ENT merge of (${SHA::7})

${BASE_BRANCH/oss\//} upstream merge of ${SHA::7}

Merge failed, Please fix the conflicts using github UI or using the following commands:
\`\`\`bash
git checkout ${BASE_BRANCH}
git pull
git checkout ${OSS_LOCAL_BRANCH}
git merge ${BASE_BRANCH}
# fix conflicts and commit
git push origin ${OSS_LOCAL_BRANCH}
\`\`\`
EOF
)
    gh pr create \
      --draft \
      --label "oss-merge" \
      --base "${BASE_BRANCH}" \
      --head "${OSS_LOCAL_BRANCH}" \
      --assignee "${ACTOR}" \
      --title "[${BASE_BRANCH/oss\/release\//}] CE to ENT merge of (${SHA::7})" \
      --body "${prbody}"
    exit 0
  fi
fi
# check that there are actually changes to merge by comparing the
# merge branch to the current checked out branch
if (git diff ${BRANCH} --exit-code > /dev/null); then
  echo "there are no changes to merge"
  exit 0
fi
git push origin "${git_merge_branch}"

prbody=$(cat << EOF
[${BASE_BRANCH/oss\/release\//}] CE to ENT merge of (${SHA::7})
${BASE_BRANCH/oss\//} upstream merge of ${SHA::7}
EOF
)

gh pr create \
  --label "oss-merge" \
  --base "${BASE_BRANCH}" \
  --head "${MERGE_BRANCH}" \
  --assignee ${ACTOR} \
  --title "[${BASE_BRANCH/oss\/release\//}] CE to ENT merge of (${SHA::7})" \
  --body "${prbody}"
gh pr merge --auto --merge
# This PR will be automatically approved by the workflow shared w/ backport-assistant (.github/workflows/bot-auto-approve.yaml)
