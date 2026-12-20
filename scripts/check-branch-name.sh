#!/bin/sh
# Usage: check-branch-name.sh <branch> <base-ref>
#
# Fails when the changes since <base-ref> touch openspec/changes/ and <branch> is not
# named change/<name>. See "Workflow" in AGENTS.md.
#
# The branch name comes from whoever opens the pull request: treat it as untrusted text.
set -eu

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <branch> <base-ref>" >&2
  exit 2
fi
branch="$1"
base="$2"

if [ -z "$branch" ]; then
  echo "::error::cannot determine the branch name (detached HEAD?)" >&2
  exit 2
fi

# Three dots: only what this branch changed since it diverged from <base-ref>.
if git diff --name-only "$base"...HEAD | grep -q '^openspec/changes/'; then
  case "$branch" in
    change/*) echo "ok: '$branch' touches openspec/changes/ and is a change/<name> branch" ;;
    *)
      echo "::error::changes to openspec/changes/ must come from a change/<name> branch, not '$branch'" >&2
      exit 1
      ;;
  esac
else
  echo "ok: '$branch' does not touch openspec/changes/"
fi
