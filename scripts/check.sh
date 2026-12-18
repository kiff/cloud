#!/usr/bin/env bash
# Checks a tree as it's published (CI runs it on every pull request):
# gofmt, vet and build in each module (vet type-checks the tests too), a
# gitleaks scan of every file, and a grep for what must not be published
# (account and resource ids, internal hostnames, keys, email addresses).
# The tests themselves run once, in test.yml, each module with -race and
# Postgres.
#
#   scripts/check.sh <out-dir>
#
# gitleaks is pinned and fetched by `go run`; it needs network
# access the first time.
set -uo pipefail

GITLEAKS="github.com/zricethezav/gitleaks/v8@v8.28.0"

[[ $# -eq 1 ]] || { echo "usage: $0 <out-dir>" >&2; exit 2; }
# An out-dir that isn't there (an export that failed) stops here: without it,
# the steps below would run in the current directory, the private repo.
[[ -d "$1" ]] || { echo "no such out-dir: $1" >&2; exit 2; }
out="$(cd "$1" && pwd)"
export TZ=UTC

failed=()
step() { # label, dir, command...
	local label="$1" dir="$2"
	shift 2
	printf '==> %s\n' "$label"
	if ! (cd "$dir" && "$@"); then
		failed+=("$label")
	fi
}
unformatted() { local f; f="$(gofmt -l .)"; [[ -z "$f" ]] || { echo "$f"; return 1; }; }

# A bidi control (U+202A-202E, U+2066-2069) is written as an escape in code, never raw: raw, it can make code read
# other than it runs. The words, which show them to people, may hold them.
nobidi() { # grep: 1 is none found (a pass), 0 is found, anything else is a check that didn't run: both fail
	local rc=0
	LC_ALL=C.UTF-8 grep -rnP --include='*.go' --include='*.ts' --include='*.js' --include='*.sh' --include='*.py' \
		--exclude-dir=words --exclude-dir=node_modules '[\x{202A}-\x{202E}\x{2066}-\x{2069}]' . || rc=$?
	case $rc in
	1) return 0 ;;
	0) echo "a raw bidi control is in code: write it as an escape (\\u202e)"; return 1 ;;
	*) echo "the bidi check couldn't run (grep exit $rc)"; return 1 ;;
	esac
}
step "no raw bidi control in code" "$out" nobidi

for mod in contract gateway api web; do
	step "$mod: gofmt" "$out/$mod" unformatted
	step "$mod: go vet" "$out/$mod" go vet ./...
	step "$mod: go build" "$out/$mod" go build ./...
done

step "gitleaks" "$out" go run "$GITLEAKS" dir --no-banner --redact -v .

# What must never be in the public tree. Each line: a label and an
# extended regex. Any match fails the check.
deny=(
	"AWS account id|(^|[^0-9a-fA-F])[0-9]{12}([^0-9a-fA-F]|$)"
	"AWS ARN or host|arn:aws|amazonaws\.com"
	"Secrets Manager name|(^|[^/A-Za-z0-9.])kiff/cloud/[a-z0-9]"
	"EC2 instance id|\bi-[0-9a-f]{8}([0-9a-f]{9})?\b"
	"internal hostname|[a-z0-9-]+\.(internal|local|lan|corp)([^a-z]|$)|ip-[0-9]+-[0-9]+-[0-9]+-[0-9]+"
	"private key block|BEGIN [A-Z ]*PRIVATE KEY"
	"live API key|(sk|pk|rk|whsec)_live_[A-Za-z0-9]+"
	"Stripe or Clerk object id|(price|prod|cus|sub|acct|org|user)_[A-Za-z0-9]{14,}"
	"kiff hostname beyond the public ones|[a-z0-9][a-z0-9.-]*\.kiff\.dev"
	"email address|[A-Za-z0-9][A-Za-z0-9._%+-]*@[A-Za-z0-9.-]+\.[a-z]{2,}"
	# Prices: KIFF publishes its own (PRICING.md, the pricing and terms
	# pages). A price anywhere else is caught.
	"price in dollars|\\\$[0-9][0-9,]*(\.[0-9]+)?([kKmM]\b|/mo|/yr|/month|/year)"
	# A euro price, either way round (€8.99/mo, 8,99 € a month). A bare
	# amount is a Card's limit in a test (€5), not a price.
	"price in euros|(€|EUR) ?[0-9][0-9.,]*( ?(/ ?(mo|yr|month|year|seat)|a (month|year|seat)|per (month|year|seat|person)))|[0-9][0-9.,]* ?(€|EUR)( ?(/ ?(mo|yr|month|year|seat)|a (month|year|seat)|per (month|year|seat|person)))"
	# kiff-cloud's issues and RFCs are private. IETF RFCs have four digits,
	# and references to public repos (kiff/tafs#N) name their repo.
	"private issue reference|kiff(/kiff)?-cloud ?#|(^|[^A-Za-z0-9/_&.])#[0-9]{2,5}\b"
	"private RFC reference|\bRFC[ -]?[0-9]{1,3}\b"
	# A tenant id shaped like a real one (made-up ids in tests read tnt_test,
	# tnt_other, tnt_example9).
	# A link to KIFF's private source repository: its issues, files and pages.
	"private repository link|github\.com/kiff/kiff-cloud\b"
	"real-looking tenant id|tnt_01[0-9a-z]{4,}"
	# Who decided something, never the requirement itself: "the PM", a
	# ruling's time stamp, and a reference cut short to "(review on)", or ending in an issue number "(read on #12)".
	"coordination note|\bthe PM\b|\bPM's\b|\(PM[ ,)]|\bPM [0-9]{1,2}:[0-9]{2}|\b(review|probe|ask|point|negatives|read) (on|of)( [A-Za-z0-9/_.-]*#[0-9]+)?\)"
	# A path into kiff-cloud that the export does not carry: design docs,
	# demos, the smoke and Stripe scripts, AGENTS.md, the desktop doc by name.
	# The API's server, its HTTP layer and the deploy are public. Exported paths
	# read as they do here (api/..., internal/...), never apps/...
	"private path reference|(^|[^A-Za-z0-9_./-])(apps/(api|web|gateway)/|docs/|demos?/|spikes/|sdks/|infra/|skills/|scripts/(demo|stripe|smoke)|AGENTS\.md|desktop-client\.md|HANDOFF|BRIEF-|RECORD\.md)"
)
# Public names and placeholder data that match the patterns above, as
# whole matches.
# planque.kiff.dev is named in a doc comment, status.kiff.dev in the README; ai@ and user@ are test actors;
# sk_live_secret and sk_live_abc are the redaction tests' fake credentials.
# accounts.kiff.dev is the sign-in provider's account page, ops@ the sender of
# KIFF's emails and support@ their reply-to, all three seen by every customer;
# #666 and #666666 are an email's grey text colour, not issues.
# legal@ and hello@ are the addresses the site's legal and contact pages give;
# clerk.kiff.dev is the sign-in provider's own host, which every browser loads;
# tafs.kiff.dev is tafs on the web's own address, its sign-in's way back and CORS origin;
# any .example domain is reserved for examples; pk_live_xyz is the sign-in
# tests' made-up publishable key.
allow='(api|app|mcp|www|planque|status|accounts|clerk|cloud\.tafs|tafs)\.kiff\.dev|(security|privacy|gabriel|ai|ops|support|legal|hello)@kiff\.dev|:#666(666)?|user@app\.kiff\.dev|[^@]+@(example\.(com|org|net|invalid|test)|[a-z0-9.-]+\.example|x\.io|kiff\.test|acme\.test)|sk_live_(secret|abc)|pk_live_xyz'

# Files whose hits under one rule are public already, as they are: text the
# site serves today (its pages, posts, decks, docs and generated lists), a
# vendored library, or a guard test's own list of banned words. Each line: the
# rule's label, "|", and an extended regex for the path as grep prints it
# (./web/...).
allow_in=(
	# Served text: the blog, the archive of earlier pages, the decks, the docs
	# pages, the whitepaper, llms.txt, the proofs and spots pages, and the
	# generated lists the site shows (apps, invariants), with their sample
	# order numbers, design names, source paths and contact addresses.
	"private issue reference|\./web/internal/content/(blog|archive|apps)/"
	"private RFC reference|\./web/internal/content/(blog|archive|whitepaper|invariants)/"
	"private path reference|\./web/internal/content/(archive|blog|decks|docs|invariants|proofs|quickstart|spots|videos|whitepaper)/"
	"email address|\./web/internal/content/(blog|docs|llmstxt)/"
	"kiff hostname beyond the public ones|\./web/internal/content/(archive|blog|decks|docs)/"
	# A vendored library (open-props), minified: its colours read like numbers.
	"private issue reference|\./web/internal/assets/static/open-props\.min\.css"
	# The demo's sample orders ("Refund order #8812"), shown on the site.
	"private issue reference|\./web/internal/delegate/catalog\.go"
	# The archive of earlier pages, as kiff.dev serves it: links a visitor
	# can't open, kept as served.
	"private repository link|\./web/internal/content/archive/"
	# Page-voice guards: the words a served page must never contain.
	"private repository link|\./web/internal/handlers/(landing|pricing)_test\.go"
	"private path reference|\./web/internal/handlers/(dpa|legal_pages|privacy|sla|support|terms)_test\.go"
	# The quickstart's commands append to the user's own AGENTS.md.
	"private path reference|\./web/internal/content/quickstart/quickstart\.go"
	# The media bucket's URL, as kiff.dev serves it in a post and the videos
	# list: an account id, not a secret.
	"AWS account id|\./web/internal/content/(blog/posts/from-a-refund-tool-to-a-governed-mcp-agent\.md|videos/videos\.go)"
	"AWS ARN or host|\./web/internal/content/(blog/posts/from-a-refund-tool-to-a-governed-mcp-agent\.md|videos/videos\.go)"
	# Published prices: the pricing and terms pages, the words that quote them
	# and their tests, llms.txt, and the figures in the decks and proofs.
	"price in euros|\./web/internal/(content/llmstxt/|pages/(pricing|terms)(\.templ|_templ\.go)|pages/tafs_words_[a-z]{2}\.go|pages/tafs_test\.go|handlers/(tafs|terms)_test\.go)"
	"price in dollars|\./web/internal/content/(decks|proofs)/"
	# The deploy's check that the box's role may read each secret matches
	# secrets by the shape of their ARN (arn:aws:secretsmanager:*), not one ARN:
	# a real ARN carries the account id, which its own rule still catches.
	"AWS ARN or host|\./scripts/check-deploy-secrets\.sh"
	# The Mac day's script writes ARNs by their shape (the release role's
	# principal, Scheduler's EC2 targets) and reads the account id from the
	# caller: an account id here would still fail its own rule.
	"AWS ARN or host|\./deploy/cloud-mac/aws\.sh"
	"AWS ARN or host|\./deploy/kiff-verify/aws\.sh"
	"AWS ARN or host|\./deploy/narrow-secrets/aws\.sh"
)

# Backups an in-place edit can leave (BSD sed -i -e, .bak, .orig).
printf '==> no editor backups\n'
backups="$(cd "$out" && find . -type f \( -name '*-e' -o -name '*.bak' -o -name '*.orig' -o -name '*~' \) )"
if [[ -n "$backups" ]]; then
	echo "$backups"
	failed+=("backups")
fi

printf '==> grep for what must not be published\n'
grep_failed=0
for rule in "${deny[@]}"; do
	label="${rule%%|*}"
	re="${rule#*|}"
	hits="$(cd "$out" && grep -rnoIE "$re" . | grep -vE "^[^:]+:[0-9]+:($allow)$" || true)"
	for one in "${allow_in[@]}"; do
		[[ "${one%%|*}" == "$label" ]] || continue
		hits="$(grep -vE "^(${one#*|})[^:]*:[0-9]+:" <<<"$hits" || true)"
	done
	if [[ -n "$hits" ]]; then
		echo "-- $label"
		echo "$hits"
		grep_failed=1
	fi
done
[[ $grep_failed -eq 0 ]] || failed+=("grep")

# A workflow job's env is printed in clear at the top of each step's log, and this repository's logs are
# public. So a value that names an account, a person, a key or a repository by id is read as `secrets.*`
# (masked), never `vars.*`. Checked in the repository's own workflows, which the published tree doesn't
# carry. The rule tries itself first on a line it must catch and one it must pass, so it never passes by
# matching nothing.
id_vars() { # files...: the `vars.NAME` reads whose NAME carries ids
	grep -noE 'vars\.[A-Z0-9_]+' "$@" 2>/dev/null |
		grep -E 'vars\.[A-Z0-9_]*(TENANT|SUBJECT|SERVICE_ACCOUNT|_EMAIL$|_IDS?$|_KEYS?$)' |
		# Clerk's publishable key is public by design: every page that signs in serves it.
		grep -vE 'vars\.KIFF_CLERK_PUBLISHABLE_KEY$' || true
}
printf '==> no id read from a workflow variable\n'
repo="$(cd "$(dirname "$0")/.." && pwd)"
probe="$(mktemp)"
printf '%s\n' '      KIFF_GOOGLE_TEST_TENANTS: ${{ vars.KIFF_GOOGLE_TEST_TENANTS }}' > "$probe"
caught="$(id_vars "$probe")"
printf '%s\n' '      KIFF_GOOGLE_TEST_TENANTS: ${{ secrets.KIFF_GOOGLE_TEST_TENANTS }}' '      KIFF_CLERK_PUBLISHABLE_KEY: ${{ vars.KIFF_CLERK_PUBLISHABLE_KEY }}' > "$probe"
passed="$(id_vars "$probe")"
rm -f "$probe"
if [[ -z "$caught" || -n "$passed" ]]; then
	echo "the rule itself is broken: it must catch a vars.*TENANTS read and pass the secrets.* form"
	failed+=("id vars")
elif [[ ! -d "$repo/.github/workflows" ]]; then
	echo "no workflows at $repo/.github/workflows: run scripts/check.sh from this repository's checkout"
	failed+=("id vars")
else
	hits="$(id_vars "$repo"/.github/workflows/*.yml)"
	if [[ -n "$hits" ]]; then
		echo "$hits"
		echo "read these from secrets.*: a job's env shows vars.* in clear in the public log"
		failed+=("id vars")
	fi
fi

# This repository is public, the whole of it: its code, docs and tests say each rule as itself, never
# where it came from. So no planning thread, no PM, no dated rule, and no team's own name for its
# working lanes. Those names are matched by the first 16 hex digits of their SHA-256, so this script
# doesn't spell them out either. To add one: printf %s NAME | sha256sum | cut -c1-16.
# The matcher is scripts/public_text.py. Skipped: this script, that one, and the two files that name a public GitHub account on purpose (the investors
# deck links it; the skills page's guard test lists it among the words that page must not say).
# Given paths, it reads those instead: the check first runs on a planted line it must catch, so it
# never passes by matching nothing.
public_text() { # [paths...]
	(cd "$repo" && python3 scripts/public_text.py "$@")
}
printf '==> public text says the rule, not who set it\n'
probe="$(mktemp)"
printf '%s\n' "// as decided on kiff/work, owner's 22 Nov" "// $(printf 'qa%skiff' -)" "// $(printf 'The P%s said so' M)" \
	"// $(printf 'P%s: merge it' M)" "// doors open at 4:30 PM: bring a badge" > "$probe"
if [[ "$(public_text "$probe" | grep -c "^$probe:")" -ne 4 ]]; then
	echo "the public-text check missed a planted line"
	failed+=("public text")
fi
rm -f "$probe"
# A pull request's text (--text, read from stdin): a status line and a coding session's link are caught, the
# standard footer passes.
if printf '%s\n' "Fix the gate" "$(printf 'READ%s → go' Y)" | public_text --text >/dev/null \
	|| printf '%s\n' "Fix the gate" "$(printf 'https://claude.ai/code/%s_0123abc' session)" | public_text --text >/dev/null \
	|| ! printf '%s\n' "Fix the gate" "🤖 Generated with [Claude Code](https://claude.com/claude-code)" | public_text --text >/dev/null; then
	echo "the public-text check read a pull request's text wrongly"
	failed+=("public text")
fi
# --text FILE reads the file, never the tree: a planted name in it is caught, and a third argument is refused.
probe="$(mktemp)"
printf '%s\n' "Fix the gate" "$(printf 'as tafs%scloud said' -)" > "$probe"
if public_text --text "$probe" >/dev/null || public_text --text "$probe" "$probe" >/dev/null 2>&1; then
	echo "the public-text check didn't read a text file it was given"
	failed+=("public text")
fi
rm -f "$probe"
public_text || failed+=("public text")
# Its own tests: a name inside a longer hyphenated word is found, a word that only shares a part with one is left, a
# word of 20,000 parts is read in under 5 s, and the list is the one every public repository shares.
(cd "$repo" && python3 -W error -m unittest discover -s scripts -p 'test_*.py' 2>&1 | tail -1) | grep -qx OK \
	|| { echo "the public-text check's tests failed: python3 -m unittest discover -s scripts -p 'test_*.py'"; failed+=("public text"); }

# The logs the host ships keep what /security and /privacy say they keep (7 days in CloudWatch): every entry of the
# agent's config names it, since the agent sets a group's retention from each entry, so one without it, or with
# another number, would leave the group to whatever was set by hand.
printf '==> %s\n' "log retention"
if ! python3 - "$out/scripts/cloudwatch-agent.json" <<'PY'
import json, sys
entries = json.load(open(sys.argv[1]))["logs"]["logs_collected"]["files"]["collect_list"]
bad = [e.get("file_path", "?") for e in entries if e.get("retention_in_days") != 7]
if not entries or bad:
    print("cloudwatch-agent.json: every log entry needs retention_in_days 7:", ", ".join(bad) or "none listed")
    sys.exit(1)
PY
then
	failed+=("log retention")
fi

if [[ ${#failed[@]} -gt 0 ]]; then
	printf '\nFAILED:\n'
	printf '  %s\n' "${failed[@]}"
	exit 1
fi
printf '\nall checks passed on %s\n' "$out"
