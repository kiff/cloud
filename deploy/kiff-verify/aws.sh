#!/usr/bin/env bash
# kiff-verify: a backup for pull-request CI while GitHub Actions is down. A
# person starts one build for one repository and commit; the build runs that
# commit's own ci/verify.sh (the same commands as its CI test job); a small
# function then posts the commit status `kiff-verify` on that commit.
#
#   deploy/kiff-verify/aws.sh up          print what it would make or change (default)
#   KIFF_VERIFY_APPLY=1 deploy/kiff-verify/aws.sh up    make or update it all
#   deploy/kiff-verify/aws.sh start <repo> <40-hex sha>  start one build
#   deploy/kiff-verify/aws.sh status      what exists
#
# What it makes, in one region:
# - CodeBuild projects `kiff-verify` (agents, planque, tafs, chutchut) and
#   `kiff-verify-pg` (cloud: privileged, for the Postgres its tests start, a
#   stated choice for that project alone; AWS runs each build on its own host).
#   No VPC: a build reaches the public internet only (planque's tests that
#   dial vendors' public MCP hosts work there), never anything inside our AWS.
#   Its role writes its own log group and nothing else: no secret, no deploy
#   right. The source is an anonymous clone of a public repository.
# - The function `kiff-verify-status` (status.py), called by the EventBridge
#   rule `kiff-verify-done` when one of those two projects' builds ends. It
#   reads the repository and commit from the build as it was started, never
#   from anything the build wrote, and posts success only for SUCCEEDED. Its
#   role may read one secret, look up builds of those two projects, and write
#   its own logs.
# - The secret `kiff-verify/github-status`, made empty. A person puts a
#   fine-grained GitHub token in it (the five repositories, commit statuses
#   only, 90 days) in the console; until then the function posts nothing.
# - Log groups /aws/codebuild/kiff-verify and /aws/lambda/kiff-verify-status,
#   kept 14 days.
#
# Who may start a build: whoever holds codebuild:StartBuild on these projects
# in this account; grant it to no one else.
#
# Cost (eu-west-1 list prices): general1.medium is $0.01 a build minute; a
# build that doesn't run costs nothing. The secret is about $0.40 a month.
set -euo pipefail

REGION=${KIFF_VERIFY_REGION:-eu-west-1}
APPLY=${KIFF_VERIFY_APPLY:-}
NAME=kiff-verify
PG=kiff-verify-pg
FN=kiff-verify-status
RULE=kiff-verify-done
SECRET=kiff-verify/github-status
BUILD_ROLE=kiff-verify-build
FN_ROLE=kiff-verify-status
LOGS=/aws/codebuild/kiff-verify
TAG="Key=Purpose,Value=$NAME"
IMAGE=aws/codebuild/amazonlinux-x86_64-standard:5.0
COMPUTE=BUILD_GENERAL1_MEDIUM
export AWS_PAGER=""
HERE=$(cd "$(dirname "$0")" && pwd)
AWS_BIN=$(command -v aws) || { echo "the AWS CLI isn't installed" >&2; exit 1; }
aws() { "$AWS_BIN" --region "$REGION" "$@"; }
log() { echo "$(date -u +%H:%M:%SZ) $*" >&2; }
die() { echo "$*" >&2; exit 1; }
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
# Run a change, or say what it would be.
do_() { if [ -n "$APPLY" ]; then "$@"; else log "would: ${*:1:4} …"; fi; }

# The build: an anonymous clone of the commit started with, then its own ci/verify.sh. The repository and the
# commit are checked before anything is fetched; the cloud build first starts the Postgres its tests use.
buildspec() { # pg: "" or 1
  local pg=$1
  cat <<EOF
version: 0.2
env:
  shell: bash
phases:
  install:
    runtime-versions:
      golang: latest
      nodejs: 22
      python: 3.12
  build:
    commands:
      - case "\$REPO" in cloud|agents|planque|tafs|chutchut) ;; *) echo "not a repository kiff-verify checks"; exit 1 ;; esac
      - echo "\$SHA" | grep -Eq '^[0-9a-f]{40}$' || { echo "SHA isn't a full commit"; exit 1; }
EOF
  if [ -n "$pg" ]; then
    cat <<'EOF'
      - docker run -d --name pg -e POSTGRES_PASSWORD=verify -e POSTGRES_DB=kiff -p 5432:5432 public.ecr.aws/docker/library/postgres:16
      - for i in $(seq 1 30); do docker exec pg pg_isready -U postgres >/dev/null 2>&1 && break; sleep 2; done
      - export KIFF_TEST_POSTGRES_URL=postgres://postgres:verify@127.0.0.1:5432/kiff?sslmode=disable
EOF
  fi
  cat <<'EOF'
      - export GOTOOLCHAIN=auto
      - git init -q src && cd src && git fetch -q --depth 1 "https://github.com/kiff/$REPO.git" "$SHA" && git checkout -q FETCH_HEAD
      - test -f ci/verify.sh || { echo "this commit has no ci/verify.sh"; exit 1; }
      - bash ci/verify.sh
EOF
}

account() { aws sts get-caller-identity --query Account --output text; }

roles() {
  local acct=$1
  local build_trust="{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"codebuild.amazonaws.com\"},\"Action\":\"sts:AssumeRole\",\"Condition\":{\"StringEquals\":{\"aws:SourceAccount\":\"$acct\"}}}]}"
  local fn_trust="{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"lambda.amazonaws.com\"},\"Action\":\"sts:AssumeRole\"}]}"
  if ! aws iam get-role --role-name $BUILD_ROLE >/dev/null 2>&1; then
    do_ aws iam create-role --role-name $BUILD_ROLE --tags "$TAG" --assume-role-policy-document "$build_trust" >/dev/null
  fi
  do_ aws iam put-role-policy --role-name $BUILD_ROLE --policy-name logs-only --policy-document "{
    \"Version\": \"2012-10-17\",
    \"Statement\": [{\"Effect\": \"Allow\", \"Action\": [\"logs:CreateLogStream\", \"logs:PutLogEvents\"],
      \"Resource\": \"arn:aws:logs:$REGION:$acct:log-group:$LOGS:*\"}]
  }"
  if ! aws iam get-role --role-name $FN_ROLE >/dev/null 2>&1; then
    do_ aws iam create-role --role-name $FN_ROLE --tags "$TAG" --assume-role-policy-document "$fn_trust" >/dev/null
  fi
  do_ aws iam put-role-policy --role-name $FN_ROLE --policy-name read-builds-and-token --policy-document "{
    \"Version\": \"2012-10-17\",
    \"Statement\": [
      {\"Effect\": \"Allow\", \"Action\": \"codebuild:BatchGetBuilds\",
       \"Resource\": [\"arn:aws:codebuild:$REGION:$acct:project/$NAME\", \"arn:aws:codebuild:$REGION:$acct:project/$PG\"]},
      {\"Effect\": \"Allow\", \"Action\": \"secretsmanager:GetSecretValue\",
       \"Resource\": \"arn:aws:secretsmanager:$REGION:$acct:secret:$SECRET-*\"},
      {\"Effect\": \"Allow\", \"Action\": [\"logs:CreateLogGroup\", \"logs:CreateLogStream\", \"logs:PutLogEvents\"],
       \"Resource\": \"arn:aws:logs:$REGION:$acct:log-group:/aws/lambda/$FN:*\"}
    ]
  }"
}

project() { # name, privileged true|false, acct
  local name=$1 priv=$2 acct=$3 spec
  buildspec "$([ "$priv" = true ] && echo 1)" > "$TMP/spec-$name"
  local src env logs
  src=$(python3 -c 'import json,sys;print(json.dumps({"type":"NO_SOURCE","buildspec":open(sys.argv[1]).read()}))' "$TMP/spec-$name")
  env="{\"type\":\"LINUX_CONTAINER\",\"image\":\"$IMAGE\",\"computeType\":\"$COMPUTE\",\"privilegedMode\":$priv}"
  logs="{\"cloudWatchLogs\":{\"status\":\"ENABLED\",\"groupName\":\"$LOGS\",\"streamName\":\"$name\"}}"
  local role="arn:aws:iam::$acct:role/$BUILD_ROLE"
  if aws codebuild batch-get-projects --names "$name" --query 'projects[0].name' --output text 2>/dev/null | grep -qx "$name"; then
    do_ aws codebuild update-project --name "$name" --source "$src" --environment "$env" --logs-config "$logs" \
      --service-role "$role" --timeout-in-minutes 30 --artifacts type=NO_ARTIFACTS >/dev/null
  else
    do_ aws codebuild create-project --name "$name" --source "$src" --environment "$env" --logs-config "$logs" \
      --service-role "$role" --timeout-in-minutes 30 --artifacts type=NO_ARTIFACTS --tags "key=Purpose,value=$NAME" >/dev/null
  fi
  log "project $name (privileged $priv)"
}

function_() { # acct
  local acct=$1 zip=$TMP/status.zip
  # What a build must have run as for a success to be posted: the projects as this script defines them.
  buildspec "" > "$TMP/spec"; buildspec 1 > "$TMP/spec-pg"
  python3 - "$TMP" "$NAME" "$PG" "$IMAGE" "$COMPUTE" "arn:aws:iam::$acct:role/$BUILD_ROLE" <<'PYX'
import hashlib, json, sys
d, name, pg, image, compute, role = sys.argv[1:]
spec = lambda f: hashlib.sha256(open(f"{d}/{f}", "rb").read()).hexdigest()
json.dump({"image": image, "compute": compute, "service_role": role,
           "projects": {name: {"buildspec_sha256": spec("spec"), "privileged": False},
                        pg: {"buildspec_sha256": spec("spec-pg"), "privileged": True}}},
          open(f"{d}/expect.json", "w"), indent=1)
PYX
  (cd "$HERE" && python3 -c 'import zipfile,sys;z=zipfile.ZipFile(sys.argv[1],"w",zipfile.ZIP_DEFLATED);z.write("status.py");z.write(sys.argv[2],"expect.json");z.close()' "$zip" "$TMP/expect.json")
  local env="Variables={TOKEN_SECRET=$SECRET}"
  if aws lambda get-function --function-name $FN >/dev/null 2>&1; then
    do_ aws lambda update-function-code --function-name $FN --zip-file "fileb://$zip" >/dev/null
    do_ aws lambda wait function-updated-v2 --function-name $FN
    do_ aws lambda update-function-configuration --function-name $FN --environment "$env" --timeout 30 >/dev/null
  else
    for i in 1 2 3 4 5 6; do # a new role takes a few seconds to be assumable
      [ -z "$APPLY" ] && { log "would: create function $FN"; break; }
      aws lambda create-function --function-name $FN --runtime python3.12 --architectures arm64 --handler status.handler \
        --role "arn:aws:iam::$acct:role/$FN_ROLE" --zip-file "fileb://$zip" --timeout 30 --environment "$env" \
        --tags Purpose=$NAME >/dev/null 2>&1 && break
      [ "$i" = 6 ] && die "could not create $FN"
      sleep 10
    done
  fi
  log "function $FN"
}

rule() { # acct
  local acct=$1 fn_arn="arn:aws:lambda:$REGION:$acct:function:$FN"
  local pattern="{\"source\":[\"aws.codebuild\"],\"account\":[\"$acct\"],\"detail-type\":[\"CodeBuild Build State Change\"],\"detail\":{\"project-name\":[\"$NAME\",\"$PG\"],\"build-status\":[\"SUCCEEDED\",\"FAILED\",\"STOPPED\",\"FAULT\",\"TIMED_OUT\"]}}"
  do_ aws events put-rule --name $RULE --event-pattern "$pattern" --state ENABLED --tags "$TAG" >/dev/null
  do_ aws lambda add-permission --function-name $FN --statement-id $RULE --action lambda:InvokeFunction \
    --principal events.amazonaws.com --source-arn "arn:aws:events:$REGION:$acct:rule/$RULE" >/dev/null 2>&1 || true
  do_ aws events put-targets --rule $RULE --targets "Id=status,Arn=$fn_arn" >/dev/null
  log "rule $RULE → $FN"
}

loggroup() { # name: made once, kept 14 days
  if ! aws logs describe-log-groups --log-group-name-prefix "$1" --query 'logGroups[].logGroupName' --output text | tr '\t' '\n' | grep -qx "$1"; then
    do_ aws logs create-log-group --log-group-name "$1" --tags Purpose=$NAME
  fi
  do_ aws logs put-retention-policy --log-group-name "$1" --retention-in-days 14
  log "log group $1"
}

up() {
  local acct; acct=$(account)
  [ -n "$APPLY" ] || log "dry run: nothing is changed (KIFF_VERIFY_APPLY=1 applies)"
  loggroup $LOGS
  if ! aws secretsmanager describe-secret --secret-id $SECRET >/dev/null 2>&1; then
    do_ aws secretsmanager create-secret --name $SECRET --description "kiff-verify: a fine-grained GitHub token, commit statuses only" --tags "$TAG" >/dev/null
    log "secret $SECRET (empty)"
  fi
  # Only the status function reads the token: a deny for every other principal, admins and wide roles included.
  do_ aws secretsmanager put-resource-policy --secret-id $SECRET --block-public-policy --resource-policy "{
    \"Version\": \"2012-10-17\",
    \"Statement\": [{\"Sid\": \"OnlyTheStatusFunction\", \"Effect\": \"Deny\", \"Principal\": \"*\",
      \"Action\": \"secretsmanager:GetSecretValue\", \"Resource\": \"*\",
      \"Condition\": {\"StringNotEquals\": {\"aws:PrincipalArn\": \"arn:aws:iam::$acct:role/$FN_ROLE\"}}}]
  }" >/dev/null
  log "secret $SECRET: only $FN_ROLE may read it"
  roles "$acct"
  [ -z "$APPLY" ] || sleep 10 # new roles become assumable
  project $NAME false "$acct"
  project $PG true "$acct"
  function_ "$acct"
  loggroup /aws/lambda/$FN
  rule "$acct"
  [ -z "$APPLY" ] || status
}

start() { # repo, sha
  local repo=${1:-} sha=${2:-} name=$NAME
  case "$repo" in cloud) name=$PG ;; agents|planque|tafs|chutchut) ;; *) die "usage: start <cloud|agents|planque|tafs|chutchut> <40-hex sha>" ;; esac
  [[ $sha =~ ^[0-9a-f]{40}$ ]] || die "the commit must be a full 40-character sha"
  aws codebuild start-build --project-name "$name" \
    --environment-variables-override "name=REPO,value=$repo,type=PLAINTEXT" "name=SHA,value=$sha,type=PLAINTEXT" \
    --query 'build.[id,buildStatus]' --output text
}

status() {
  aws codebuild batch-get-projects --names $NAME $PG --query 'projects[].[name,environment.privilegedMode,environment.computeType]' --output text
  aws lambda get-function-configuration --function-name $FN --query '[FunctionName,Runtime,LastUpdateStatus]' --output text 2>/dev/null || echo "function: none"
  aws events describe-rule --name $RULE --query '[Name,State]' --output text 2>/dev/null || echo "rule: none"
  aws events list-targets-by-rule --rule $RULE --query 'Targets[].Id' --output text 2>/dev/null || true
  aws secretsmanager describe-secret --secret-id $SECRET --query '[Name,length(VersionIdsToStages||`{}`)]' --output text 2>/dev/null || echo "secret: none"
}

case "${1:-up}" in
  up) up ;;
  start) shift; start "$@" ;;
  status) status ;;
  *) sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
