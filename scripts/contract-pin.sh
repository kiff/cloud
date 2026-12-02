#!/usr/bin/env bash
# The connection contract at the deploy (deploy.yml, dry-run): the registration cases a connector is pinned to run through
# this commit's rules, so a KIFF that would refuse what the connector sends in production never deploys.
#
#   scripts/contract-pin.sh <owner/repo>…   # each connector whose main go.mod may pin github.com/kiff/cloud/contract
#
# For each: its main branch's go.mod, read from GitHub (the repos are public). A connector that doesn't require the contract
# yet is skipped, and the run's summary says so (the bootstrap: before its own batch, it pins nothing). A go.mod that
# can't be read, or a pin that doesn't parse, stops the deploy: an unknown pin is not a pass. A connector's live pin (its
# health answer's `contract`) is read too when CONTRACT_LIVE_<NAME> names its health URL (a repository variable), and
# both pins' cases run: the live one runs in production now, main's is the next. A live pin that can't be read, or isn't a
# commit of this repository, stops the deploy as main's would.
set -euo pipefail
summary() { echo "$1"; [ -n "${GITHUB_STEP_SUMMARY:-}" ] && echo "- $1" >> "$GITHUB_STEP_SUMMARY" || true; }
pin_of() { # a go.mod's require of the contract: the commit of its pseudo-version, "" when it requires none
	local line
	line=$(grep -E '^\s*(require\s+)?github\.com/kiff/cloud/contract\s' <<<"$1" | head -1 || true)
	[ -z "$line" ] && { echo ""; return 0; }
	local v=${line##* }
	[[ "$v" =~ ^v0\.0\.0-[0-9]{14}-([0-9a-f]{12})$ ]] || { echo "BAD:$v"; return 0; }
	echo "${BASH_REMATCH[1]}"
}
status=0
for repo in "$@"; do
	name=${repo##*/}
	if ! mod=$(curl -fsSL --retry 3 "https://raw.githubusercontent.com/$repo/main/go.mod"); then
		summary "contract: $repo's go.mod couldn't be read: the deploy stops (an unknown pin is not a pass)"
		status=1; continue
	fi
	pin=$(pin_of "$mod")
	if [ -z "$pin" ]; then
		summary "contract: $repo isn't on the contract yet (its go.mod requires none): skipped"
		continue
	fi
	if [[ "$pin" == BAD:* ]]; then
		summary "contract: $repo's pin ${pin#BAD:} isn't a pseudo-version of a commit: the deploy stops"
		status=1; continue
	fi
	pins=("$pin")
	var="CONTRACT_LIVE_$(tr 'a-z-' 'A-Z_' <<<"$name")"
	if [ -n "${!var:-}" ]; then
		live=$(curl -fsS --retry 3 "${!var}" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("contract",""))' || true)
		if [[ ! "$live" =~ (^|-)([0-9a-f]{12})$ ]]; then
			summary "contract: $repo's live pin couldn't be read from its health answer: the deploy stops"
			status=1; continue
		fi
		[ "${BASH_REMATCH[2]}" != "$pin" ] && pins+=("${BASH_REMATCH[2]}")
	fi
	for at in "${pins[@]}"; do
		# The checkout has the whole history (deploy.yml, fetch-depth 0), so a pin's 12-digit commit resolves here; one
		# that doesn't (a live pin from a commit this repository never had included) is unknown, and unknown is not a pass.
		if ! git rev-parse -q --verify "$at^{commit}" >/dev/null; then
			summary "contract: $repo is pinned to $at, which isn't a commit of this repository: the deploy stops"
			status=1; continue
		fi
		file="${RUNNER_TEMP:-/tmp}/contract-$name-$at.json"
		if ! git show "$at:contract/testdata/registrations.json" > "$file" 2>/dev/null; then
			summary "contract: $repo is pinned to $at, which has no contract cases: the deploy stops"
			status=1; continue
		fi
		if (cd contract && KIFF_CONTRACT_VECTORS="$file" go test -count=1 -run TestVectorsThroughCheck ./...); then
			summary "contract: $repo's cases at $at hold on this commit"
		else
			summary "contract: this commit refuses what $repo sends at its pin $at: the deploy stops. Ship it as two shapes for one release, then refuse the old one once $repo's pin is past it."
			status=1
		fi
	done
done
exit $status
