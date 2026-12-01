#!/usr/bin/env bash
#
# scripts/rollback.sh — put KIFF's previous release back on the box in one
# step, without a build or an upload.
#
# Every successful deploy keeps its three binaries in /opt/kiff/releases/<sha>
# (scripts/deploy.sh, the last three releases) and records the release it
# replaced in /etc/kiff/previous-git-sha. A rollback installs that release's
# kiff-api, kiff-web and kiff-gateway and swaps each into its idle slot with
# scripts/swap-slot.sh, as a deploy does, so no request is dropped. The
# environment files, Caddy and the units stay as they are.
#
# Order: api, web, then gateway, the reverse of a deploy (a deploy puts the
# gateway first because a new API may need it; an old API runs with either).
#
# A rollback needs the release it goes back to to read today's database.
# KIFF's migrations are forward-only and additive, so the previous build reads
# rows written by the new one. A release whose migration breaks that says so
# in its pull request, and isn't rolled back over.
#
# After the swap the script reads back:
#   - the loopback /healthz of each new slot;
#   - the API's purchase sweep (every 30 s: expired holds, leases past their
#     time, unsettled pays), from what the new slot logs after the swap only,
#     so open cases are seen to be picked up again by the release now serving;
#   - a line after each part's swap naming its release, so a rollback that
#     stops partway reads plainly;
#   - mcp.kiff.dev's kiff-commit header, which must name the release.
# A second rollback goes forward again: the release rolled back from becomes
# the previous one.
#
# Flags:
#   --to=<sha>    go back to this kept release instead of the previous one
#   --plan        change nothing: ask the box which release it would go back to,
#                 and list the commits that rollback would undo (from this
#                 checkout's history), marking any that looks like a security
#                 fix. A rollback over a security fix takes the security
#                 reviewer's yes before it runs, so run --plan first.
#   --dry-run     print the SSM command body without sending it
#
# Needs: the AWS CLI, authed for KIFF's account; INSTANCE_ID (as deploy.sh).
#
# Exit codes:
#   0 rolled back and read back
#   1 usage error
#   2 prerequisite missing
#   5 the box refused or failed the rollback (its [remote] lines say why;
#     a kept release that doesn't match its SHA256SUMS is refused)
#   7 ssm command timed out
#   9 the public read-back doesn't name the release
#   10 --plan: this checkout doesn't have the commits to list (fetch main)
set -euo pipefail

AWS_REGION="${AWS_REGION:-eu-west-1}"
INSTANCE_ID="${INSTANCE_ID:-}"
SSM_TIMEOUT_SEC="${SSM_TIMEOUT_SEC:-180}"

to=""
dry_run=0
plan=0
for arg in "$@"; do
	case "$arg" in
		--to=*) to="${arg#*=}" ;;
		--dry-run) dry_run=1 ;;
		--plan) plan=1 ;;
		-h|--help)
			sed -n '2,/^set/p' "$0" | sed 's/^# \?//' | head -n 45
			exit 0
			;;
		*) echo "unknown flag: $arg" >&2; exit 1 ;;
	esac
done

log() { printf '[rollback] %s\n' "$*" >&2; }
fail() { log "error: $1"; exit "${2:-1}"; }

if [[ -n "$to" && ! "$to" =~ ^[0-9a-f]{7,40}$ ]]; then
	fail "--to takes a commit sha" 1
fi
[[ -n "$INSTANCE_ID" ]] || fail "INSTANCE_ID must be set (KIFF's box)" 2
if [[ $dry_run -eq 0 ]]; then
	for c in aws curl jq; do command -v "$c" >/dev/null || fail "$c not found" 2; done
	[[ $plan -eq 0 ]] || command -v git >/dev/null || fail "git not found" 2
fi

remote=$(cat <<EOF
#!/usr/bin/env bash
set -euo pipefail
TARGET="${to}"
PLAN=${plan}
log() { printf '[remote] %s\n' "\$*"; }

current=\$(cat /etc/kiff/deployed-git-sha 2>/dev/null || true)
[[ -n "\$current" ]] || { log "no deployed release recorded"; exit 21; }
if [[ -z "\$TARGET" ]]; then
  TARGET=\$(cat /etc/kiff/previous-git-sha 2>/dev/null || true)
  [[ -n "\$TARGET" ]] || { log "no previous release recorded"; exit 21; }
else
  # A short sha names the kept release it starts.
  match=\$(find /opt/kiff/releases -mindepth 1 -maxdepth 1 -type d -name "\$TARGET*" -printf '%f\n' 2>/dev/null)
  [[ \$(printf '%s\n' "\$match" | grep -c .) -eq 1 ]] || { log "no single kept release starts with \$TARGET"; ls -1 /opt/kiff/releases 2>/dev/null | sed 's/^/[remote] kept: /'; exit 23; }
  TARGET=\$match
fi
[[ "\$TARGET" != "\$current" ]] || { log "\$TARGET is already serving"; exit 22; }
release=/opt/kiff/releases/\$TARGET
for b in kiff-api kiff-web kiff-gateway; do
  [[ -x "\$release/\$b" ]] || { log "release \$TARGET has no \$b"; exit 23; }
done
# The binaries are the ones the deploy kept: their checksums were written beside them then.
(cd "\$release" && sha256sum -c --quiet SHA256SUMS) || { log "release \$TARGET doesn't match the checksums kept with it"; exit 24; }
# --plan stops here, having changed nothing: the box only says what a rollback would do.
if [[ \$PLAN -eq 1 ]]; then log "plan \$current -> \$TARGET"; exit 0; fi
log "rolling back \$current -> \$TARGET"

db_refresh_paused=0
cleanup() {
  status=\$?
  if [[ \$db_refresh_paused -eq 1 ]]; then
    systemctl restart kiff-db-credential-refresh.timer || { log "failed to restore database credential-refresh timer"; [[ \$status -eq 0 ]] && status=16; }
  fi
  exit "\$status"
}
trap cleanup EXIT

# The API first, with the credential refresh paused for its swap, as a deploy does.
if systemctl cat kiff-db-credential-refresh.timer >/dev/null 2>&1; then
  db_refresh_paused=1
  systemctl stop kiff-db-credential-refresh.timer kiff-db-credential-refresh.service
fi
# The sweep read-back reads only what the API writes after its swap: a slot's log keeps what
# that slot wrote the last time it ran, so its size is noted first.
for port in 8080 8090; do
  if [[ -f "/var/log/kiff/kiff-api-\$port.log" ]]; then
    wc -c < "/var/log/kiff/kiff-api-\$port.log" > "/run/kiff-rollback-\$port.off"
  else
    echo 0 > "/run/kiff-rollback-\$port.off"
  fi
done
install -m 0755 -o root -g root "\$release/kiff-api" /opt/kiff/bin/kiff-api
/opt/kiff/bin/swap-slot.sh api 8080 8090 kiff-api.service
log "api now \$TARGET"
if [[ \$db_refresh_paused -eq 1 ]]; then
  systemctl restart kiff-db-credential-refresh.timer
  db_refresh_paused=0
fi
install -m 0755 -o root -g root "\$release/kiff-web" /opt/kiff/bin/kiff-web
/opt/kiff/bin/swap-slot.sh web 8081 8091 kiff-web.service
log "web now \$TARGET"
install -m 0755 -o root -g root "\$release/kiff-gateway" /opt/kiff/bin/kiff-gateway
/opt/kiff/bin/swap-slot.sh gateway 8282 8292 kiff-gateway.service
log "gateway now \$TARGET"

api_port=\$(cat /etc/kiff/slot-api)
web_port=\$(cat /etc/kiff/slot-web)
gateway_port=\$(cat /etc/kiff/slot-gateway)
for i in 1 2 3 4 5 6 7 8 9 10; do
  if curl -sf http://127.0.0.1:\$api_port/healthz >/dev/null && curl -sf http://127.0.0.1:\$web_port/healthz >/dev/null && curl -sf http://127.0.0.1:\$gateway_port/healthz >/dev/null; then
    log "loopback smoke ok"
    break
  fi
  sleep 3
  [[ \$i -eq 10 ]] && { log "loopback smoke failed after 30s"; exit 13; }
done

echo "\$current" > /etc/kiff/previous-git-sha
echo "\$TARGET" > /etc/kiff/deployed-git-sha
log "serving \$TARGET (api slot \$api_port, web \$web_port, gateway \$gateway_port)"

# The API's purchase sweep runs every 30 s from its start: wait for one pass and
# show what it moved (nothing printed means no open case needed it).
sleep 35
off=\$(cat "/run/kiff-rollback-\$api_port.off" 2>/dev/null || echo 0)
since=\$(tail -c +\$((off + 1)) "/var/log/kiff/kiff-api-\$api_port.log" 2>/dev/null || true)
rm -f /run/kiff-rollback-8080.off /run/kiff-rollback-8090.off
sweep=\$(printf '%s\n' "\$since" | grep 'purchases: ' | tail -n 20 || true)
if [[ -n "\$sweep" ]]; then
  printf '%s\n' "\$sweep" | sed 's/^/[remote] sweep: /'
elif [[ -n "\$since" ]]; then
  log "sweep: no purchase line since the swap (a pass that moves nothing writes none)"
else
  log "sweep: nothing written since the swap yet"
fi
EOF
)

if [[ $dry_run -eq 1 ]]; then
	printf '%s\n' "$remote"
	exit 0
fi

params=$(mktemp)
trap 'rm -f "$params"' EXIT
jq -n --arg script "$remote" '{commands: [$script]}' > "$params"
cmd_id=$(aws --region "$AWS_REGION" ssm send-command \
	--instance-ids "$INSTANCE_ID" \
	--document-name "AWS-RunShellScript" \
	--timeout-seconds "$SSM_TIMEOUT_SEC" \
	--parameters "file://$params" \
	--query 'Command.CommandId' --output text) \
	|| fail "ssm send-command failed" 5
log "ssm command id=${cmd_id}"

deadline=$(( $(date +%s) + SSM_TIMEOUT_SEC + 30 ))
while :; do
	sleep 3
	[[ $(date +%s) -gt $deadline ]] && fail "ssm command timed out" 7
	status=$(aws --region "$AWS_REGION" ssm get-command-invocation \
		--command-id "$cmd_id" --instance-id "$INSTANCE_ID" \
		--query 'Status' --output text 2>/dev/null || echo Pending)
	case "$status" in
		Pending|InProgress|Delayed) continue ;;
		*) break ;;
	esac
done
aws --region "$AWS_REGION" ssm get-command-invocation \
	--command-id "$cmd_id" --instance-id "$INSTANCE_ID" \
	--query 'StandardOutputContent' --output text | grep -E '^\[remote\]' || true
[[ "$status" == Success ]] || fail "the box answered ${status}" 5

if [[ $plan -eq 1 ]]; then
	read -r from target < <(aws --region "$AWS_REGION" ssm get-command-invocation \
		--command-id "$cmd_id" --instance-id "$INSTANCE_ID" \
		--query 'StandardOutputContent' --output text | sed -n 's/^\[remote\] plan \([0-9a-f]*\) -> \([0-9a-f]*\)$/\1 \2/p')
	[[ -n "${from:-}" && -n "${target:-}" ]] || fail "the box named no plan" 5
	log "a rollback would put ${target} back in place of ${from}, undoing:"
	git cat-file -e "${from}^{commit}" 2>/dev/null && git cat-file -e "${target}^{commit}" 2>/dev/null \
		|| fail "this checkout doesn't have ${target}..${from}: git fetch origin main, then --plan again" 10
	undone=$(git log --format='%h %s' "${target}..${from}")
	if [[ -z "$undone" ]]; then
		log "  (no commit: ${from} is not ahead of ${target})"
	else
		# A security fix is named in its title (the labels are on its pull request): any title that reads like one is
		# marked, so the security reviewer is asked before the rollback runs. Marking too many is the safe side.
		printf '%s\n' "$undone" | while IFS= read -r line; do
			if grep -qiE 'secur|vulnerab|cve-|auth|sign(ed|ature)|secret|token|permission|refus|fails? closed|inject|escal' <<<"$line"; then
				log "  ! ${line}"
			else
				log "    ${line}"
			fi
		done
		if printf '%s\n' "$undone" | grep -qiE 'secur|vulnerab|cve-|auth|sign(ed|ature)|secret|token|permission|refus|fails? closed|inject|escal'; then
			log "a commit marked ! may be a security fix: its pull request's labels say; if it is one, the security reviewer says yes before the rollback runs"
		fi
	fi
	exit 0
fi

target=$(aws --region "$AWS_REGION" ssm get-command-invocation \
	--command-id "$cmd_id" --instance-id "$INSTANCE_ID" \
	--query 'StandardOutputContent' --output text | sed -n 's/^\[remote\] serving \([0-9a-f]*\) .*/\1/p')
live=$(curl -sI --max-time 15 https://mcp.kiff.dev/healthz | tr -d '\r' | awk -F': ' 'tolower($1) == "kiff-commit" { print $2 }')
if [[ -z "$target" || -z "$live" || "$target" != "$live"* ]]; then
	fail "mcp.kiff.dev answers kiff-commit '${live}', the release is '${target}'" 9
fi
log "rolled back: mcp.kiff.dev answers kiff-commit ${live}"
