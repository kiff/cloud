#!/usr/bin/env bash
# deploy-newest.sh <commit> <main>
#
# Says whether <commit> may deploy KIFF: only when it is main's head. Deploys
# run one at a time in kiff-deploy, but not in the order their tests finish (or
# their approvals come), so an older run reaching the box last would put older
# code back live and still pass /healthz. A newer commit on main has its own
# run, which deploys this commit's changes too.
#
# Prints "deploy", or "skip: <why>", and exits 0 either way; exits 2 when it
# can't tell (a commit it doesn't have), so the caller stops rather than
# guessing.
set -euo pipefail

commit=${1:?commit}
main=${2:?main}

for ref in "$commit" "$main"; do
  if ! git rev-parse --quiet --verify "$ref^{commit}" >/dev/null; then
    echo "$ref isn't a commit here" >&2
    exit 2
  fi
done

head=$(git rev-parse "$main^{commit}")
full=$(git rev-parse "$commit^{commit}")
if [ "$full" = "$head" ]; then
  echo deploy
elif git merge-base --is-ancestor "$full" "$head"; then
  echo "skip: main is at ${head:0:12}, newer than ${full:0:12}; its own run deploys it"
else
  echo "skip: ${full:0:12} isn't on main (main is at ${head:0:12})"
fi
