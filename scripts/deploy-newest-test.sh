#!/usr/bin/env bash
# Tests scripts/deploy-newest.sh against a small history built here, and checks
# the deploy job runs it before any AWS credential.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
script=$here/scripts/deploy-newest.sh
wf=$here/.github/workflows/deploy.yml
fail=0
expect() { # expect <name> <want> <got>
  if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want '$2', got '$3'"; fail=1; fi
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
git init -q -b main .
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t
commit() { # commit <file> → prints the new commit
  mkdir -p "$(dirname "$1")"; echo "$RANDOM" >> "$1"; git add -A; git commit -q -m "$1"; git rev-parse HEAD
}
first=$(commit api/a.go)
expect "main's head deploys" deploy "$(bash "$script" "$first" main)"
second=$(commit docs/b.md)
expect "an older commit doesn't deploy over a newer one, whatever it changed" \
  "skip: main is at ${second:0:12}, newer than ${first:0:12}; its own run deploys it" "$(bash "$script" "$first" main)"
expect "the newer one deploys" deploy "$(bash "$script" "$second" main)"
expect "a short commit id works" deploy "$(bash "$script" "${second:0:12}" main)"

git checkout -q -b side "$first"
side=$(commit web/c.go)
git checkout -q main
expect "a commit that isn't on main doesn't deploy" \
  "skip: ${side:0:12} isn't on main (main is at ${second:0:12})" "$(bash "$script" "$side" main)"

set +e
bash "$script" 0123456789abcdef0123456789abcdef01234567 main >/dev/null 2>&1
expect "an unknown commit stops with 2" 2 "$?"
set -e

# The deploy job checks out full history, runs the check, and only then takes AWS credentials.
job=$(awk '/^  deploy:/{on=1; next} on && /^  [a-z_-]+:$/{exit} on' "$wf")
line() { grep -nF "$1" <<<"$job" | head -1 | cut -d: -f1; }
depth=$(line 'fetch-depth: 0')
check=$(line 'scripts/deploy-newest.sh')
creds=$(line 'configure-aws-credentials')
if [ -n "$depth" ] && [ -n "$check" ] && [ -n "$creds" ] && [ "$depth" -lt "$check" ] && [ "$check" -lt "$creds" ]; then
  echo "ok   the deploy job checks before its AWS credentials"
else
  echo "FAIL the deploy job must check out full history, run scripts/deploy-newest.sh, then take AWS credentials"; fail=1
fi
# An older commit leaves before the approval is asked: `tested` runs the check, and the deploy job reads what it said.
tested=$(awk '/^  tested:/{on=1; next} on && /^  [a-z_-]+:$/{exit} on' "$wf")
if grep -qF 'scripts/deploy-newest.sh "$GITHUB_SHA"' <<<"$tested" && grep -qE '^      older: \$\{\{ steps\.older\.outputs\.older \}\}$' <<<"$tested" &&
  grep -qE "^    if: .*needs\.tested\.outputs\.older != 'true'$" <<<"$job"; then
  echo "ok   an older commit asks for no approval"
else
  echo "FAIL an older commit must leave before the deploy job's approval (tested's output older)"; fail=1
fi
if grep -qE '^      queue: max$' <<<"$job"; then
  echo "ok   waiting deploys keep their place (queue: max)"
else
  echo "FAIL the deploy job's concurrency needs queue: max, or a later older run cancels the newest one waiting"; fail=1
fi
check_name="- name: Only main's head deploys"
# Every step after the check carries its gate: a step without it would still run when the check skips the deploy.
gates=$(awk -v mark="$check_name" '
  function flush(  a) {
    if (blk == "") return
    if (after) { n++; if (blk !~ /\n        if: steps[.]newest[.]outputs[.]deploy == .true.(\n|$)/) { split(blk, a, "\n"); print "ungated: " a[1] } }
    if (index(blk, mark)) after = 1
    blk = ""
  }
  /^      - / { flush(); blk = $0; next }
  blk != "" { blk = blk "\n" $0 }
  END { flush(); print "after: " n + 0 }' <<<"$job")
after=$(sed -n 's/^after: //p' <<<"$gates")
if ! grep -q '^ungated: ' <<<"$gates" && [ "$after" -ge 2 ]; then
  echo "ok   all $after steps after the check carry its gate"
else
  echo "FAIL every step after the check needs its gate:"; grep '^ungated: ' <<<"$gates" | sed 's/^/       /'; fail=1
fi

exit $fail
