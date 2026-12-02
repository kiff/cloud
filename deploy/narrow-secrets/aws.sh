#!/usr/bin/env bash
# Narrows who can read two secrets in one region.
#
#   deploy/narrow-secrets/aws.sh               plan: what would change (default)
#   NARROW_APPLY=1 deploy/narrow-secrets/aws.sh up    make the changes
#   deploy/narrow-secrets/aws.sh check         read back who can read what
#
# 1. chutchut's webhook signing secret (an SSM SecureString). Under the
#    account's default key alias/aws/ssm, any identity allowed
#    ssm:GetParameter can read it, and AWS's AmazonSSMManagedInstanceCore
#    (on every managed instance's role) allows that on every parameter. So
#    the parameter moves to its own KMS key, whose key policy names exactly:
#    the person running this (manages the key, and may put and read the
#    value), and chutchut's reader role (decrypt only, only through SSM, only
#    for this parameter). The policy has no account-wide statement, so no
#    IAM policy, however broad, reaches the key.
#    The parameter is deleted and put again under the new key, because a
#    parameter's old versions stay readable by version under the key they
#    were written with. Then the reader gets a fresh container.
# 2. Four roles that nothing runs as any more (two App Runner instance
#    roles, an App Runner service role, an EC2 role with no running
#    instance) lose AWS's SecretsManagerReadWrite, which let them read and
#    write every secret. `up` checks first that no App Runner service or
#    instance in any region uses them, and stops if one does.
#
# The value is never printed: it goes through a 600 file, removed after.
set -euo pipefail

REGION=${NARROW_REGION:-eu-west-1}
APPLY=${NARROW_APPLY:-}
PARAM=/chutchut/webhook-secret
READER_ROLE=chutchut-reader
READER_FN=chutchut-reader
KEY_ALIAS=alias/chutchut-webhook-secret
IDLE_ROLES=(apprunner-instance-role AppRunnerInstanceRole kiff-ai-app-runner-role KiffMLServiceEC2Role)
IDLE_PROFILE=KiffMLServiceEC2Profile
WIDE_POLICY=arn:aws:iam::aws:policy/SecretsManagerReadWrite
INSTANCE_ROLES=(kiff-cloud-mac kiff-ec2-app-role kiff-kg-instance)
TAFS_SECRET=tafs
export AWS_PAGER=""
AWS_BIN=$(command -v aws) || { echo "the AWS CLI isn't installed" >&2; exit 1; }
aws() { "$AWS_BIN" --region "$REGION" "$@"; }
log() { echo "$(date -u +%H:%M:%SZ) $*" >&2; }
die() { echo "$*" >&2; exit 1; }
TMP=$(mktemp -d); chmod 700 "$TMP"
gone() { if command -v shred >/dev/null; then shred -u "$@"; else rm -P "$@"; fi; }
trap 'for f in "$TMP"/*; do [ -e "$f" ] && gone "$f"; done; rmdir "$TMP"' EXIT

account() { aws sts get-caller-identity --query Account --output text; }
# The key's manager: the IAM user or role running this, never the account as a whole.
manager() {
  local arn; arn=$(aws sts get-caller-identity --query Arn --output text)
  case "$arn" in
    arn:aws:iam::*:user/*) echo "$arn" ;;
    arn:aws:sts::*:assumed-role/*) local r=${arn#*:assumed-role/}; echo "arn:aws:iam::$(account):role/${r%%/*}" ;;
    *) die "run this as an IAM user or role, not as $arn" ;;
  esac
}

key_policy() { # account, manager arn
  local acct=$1 mgr=$2 param_arn="arn:aws:ssm:$REGION:$1:parameter$PARAM"
  cat <<EOF
{"Version":"2012-10-17","Statement":[
 {"Sid":"Manage","Effect":"Allow","Principal":{"AWS":"$mgr"},"Action":"kms:*","Resource":"*"},
 {"Sid":"ChutchutReaderDecrypts","Effect":"Allow","Principal":{"AWS":"arn:aws:iam::$acct:role/$READER_ROLE"},
  "Action":"kms:Decrypt","Resource":"*",
  "Condition":{"StringEquals":{"kms:ViaService":"ssm.$REGION.amazonaws.com","kms:EncryptionContext:PARAMETER_ARN":"$param_arn"}}}
]}
EOF
}

key_id() { aws kms describe-key --key-id "$KEY_ALIAS" --query KeyMetadata.KeyId --output text 2>/dev/null || true; }

# 1. The parameter's own key.
narrow_param() {
  local acct mgr id now
  acct=$(account); mgr=$(manager)
  aws ssm get-parameter --name "$PARAM" --query Parameter.Name --output text >/dev/null || die "no parameter $PARAM"
  key_policy "$acct" "$mgr" > "$TMP/policy.json"
  id=$(key_id)
  if [ -z "$id" ]; then
    if [ -z "$APPLY" ]; then log "would: create KMS key $KEY_ALIAS (rotation on) with a policy naming only its manager and $READER_ROLE"; else
      id=$(aws kms create-key --description "chutchut's webhook signing secret: its manager and chutchut's reader only" \
        --policy "file://$TMP/policy.json" --tags TagKey=Purpose,TagValue=chutchut-webhook-secret --query KeyMetadata.KeyId --output text)
      aws kms create-alias --alias-name "$KEY_ALIAS" --target-key-id "$id"
      aws kms enable-key-rotation --key-id "$id"
      log "key $KEY_ALIAS made"
    fi
  elif [ -z "$APPLY" ]; then log "would: set $KEY_ALIAS's policy to its manager and $READER_ROLE only"
  else aws kms put-key-policy --key-id "$id" --policy-name default --policy "file://$TMP/policy.json"; log "key $KEY_ALIAS: policy set"
  fi
  now=$(aws ssm describe-parameters --parameter-filters "Key=Name,Values=$PARAM" --query 'Parameters[0].KeyId' --output text)
  if [ "$now" = "$KEY_ALIAS" ] || { [ -n "$id" ] && [ "$now" = "$id" ]; }; then log "parameter $PARAM already under $KEY_ALIAS"; return; fi
  if [ -z "$APPLY" ]; then log "would: put $PARAM again under $KEY_ALIAS (delete and put: its versions under $now go), then give $READER_FN a fresh container"; return; fi
  aws ssm get-parameter --name "$PARAM" --with-decryption --query Parameter.Value --output text | tr -d '\n' > "$TMP/value"
  [ -s "$TMP/value" ] || die "read an empty value: nothing changed"
  aws ssm delete-parameter --name "$PARAM"
  aws ssm put-parameter --name "$PARAM" --type SecureString --key-id "$KEY_ALIAS" --value "file://$TMP/value" --query Version --output text >/dev/null
  gone "$TMP/value"
  log "parameter $PARAM put under $KEY_ALIAS (its earlier versions are gone)"
  aws lambda update-function-configuration --function-name "$READER_FN" --description "webhook key under $KEY_ALIAS since $(date -u +%Y-%m-%d)" --query LastUpdateStatus --output text >/dev/null
  aws lambda wait function-updated-v2 --function-name "$READER_FN"
  log "$READER_FN: fresh container"
}

# 2. The idle roles' read and write on every secret.
in_use() { # prints anything that still runs as one of the idle roles
  local r
  for r in $(aws ec2 describe-regions --query 'Regions[].RegionName' --output text); do
    "$AWS_BIN" --region "$r" ec2 describe-instances --filters "Name=iam-instance-profile.arn,Values=*/$IDLE_PROFILE" \
      --query 'Reservations[].Instances[].InstanceId' --output text 2>/dev/null | grep -q . && echo "an instance in $r uses $IDLE_PROFILE"
    "$AWS_BIN" --region "$r" apprunner list-services --query 'ServiceSummaryList[].ServiceName' --output text 2>/dev/null | grep -q . && echo "App Runner services run in $r"
  done
  return 0
}

narrow_roles() {
  local busy r
  busy=$(in_use)
  [ -z "$busy" ] || die "not changed: $busy"
  log "nothing runs as the idle roles (no App Runner service, no instance with $IDLE_PROFILE, any region)"
  for r in "${IDLE_ROLES[@]}"; do
    if aws iam list-attached-role-policies --role-name "$r" --query 'AttachedPolicies[].PolicyArn' --output text | tr '\t' '\n' | grep -qx "$WIDE_POLICY"; then
      if [ -z "$APPLY" ]; then log "would: detach SecretsManagerReadWrite from $r"
      else aws iam detach-role-policy --role-name "$r" --policy-arn "$WIDE_POLICY"; log "$r: SecretsManagerReadWrite detached"; fi
    else log "$r: no SecretsManagerReadWrite"
    fi
  done
}

# Read-backs: who reaches the key, the parameter by version, and the tafs secret.
check() {
  local acct key_arn secret_arn r decision
  acct=$(account); id=$(key_id)
  [ -n "$id" ] || die "no key $KEY_ALIAS yet"
  key_arn="arn:aws:kms:$REGION:$acct:key/$id"
  aws kms get-key-policy --key-id "$id" --policy-name default --output text > "$TMP/policy.json"
  echo "parameter: $(aws ssm describe-parameters --parameter-filters "Key=Name,Values=$PARAM" --query 'Parameters[0].[KeyId,Version]' --output text)"
  echo "key rotation: $(aws kms get-key-rotation-status --key-id "$id" --query KeyRotationEnabled --output text)"
  echo "key policy principals: $(python3 -c 'import json,sys; print(sorted({s["Principal"]["AWS"].split(":")[-1] for s in json.load(open(sys.argv[1]))["Statement"]}))' "$TMP/policy.json")"
  for r in "${INSTANCE_ROLES[@]}" "$READER_ROLE"; do
    decision=$(aws iam simulate-principal-policy --policy-source-arn "arn:aws:iam::$acct:role/$r" --action-names kms:Decrypt \
      --resource-arns "$key_arn" --resource-policy "file://$TMP/policy.json" --resource-owner "arn:aws:iam::$acct:root" \
      --context-entries "ContextKeyName=kms:ViaService,ContextKeyValues=ssm.$REGION.amazonaws.com,ContextKeyType=string" \
      "ContextKeyName=kms:EncryptionContext:PARAMETER_ARN,ContextKeyValues=arn:aws:ssm:$REGION:$acct:parameter$PARAM,ContextKeyType=string" \
      --query 'EvaluationResults[0].EvalDecision' --output text)
    echo "kms:Decrypt on the key, role $r: $decision"
  done
  secret_arn=$(aws secretsmanager describe-secret --secret-id "$TAFS_SECRET" --query ARN --output text)
  for r in "${IDLE_ROLES[@]}"; do
    decision=$(aws iam simulate-principal-policy --policy-source-arn "arn:aws:iam::$acct:role/$r" --action-names secretsmanager:GetSecretValue \
      --resource-arns "$secret_arn" --query 'EvaluationResults[0].EvalDecision' --output text)
    echo "GetSecretValue on $TAFS_SECRET, role $r: $decision"
  done
}

case "${1:-plan}" in
  plan) APPLY=; log "plan: nothing changes (NARROW_APPLY=1 $0 up applies)"; narrow_param; narrow_roles ;;
  up) [ -n "$APPLY" ] || log "dry run: NARROW_APPLY=1 applies"; narrow_param; narrow_roles; [ -z "$APPLY" ] || check ;;
  check) check ;;
  *) sed -n '2,7p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
