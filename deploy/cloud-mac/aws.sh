#!/usr/bin/env bash
# A Mac day on AWS: one mac2.metal Dedicated Host with a macOS instance on it,
# for the builds that need Xcode. AWS bills a Mac host for at least 24 hours
# from its allocation, so a day is the unit: bring it up, build, and let it
# release itself when the 24 hours are over.
#
#   deploy/cloud-mac/aws.sh up       network, host and instance, then arm the self-release
#   deploy/cloud-mac/aws.sh xcode    install Xcode from the private bucket (see below)
#   deploy/cloud-mac/aws.sh arm      arm the self-release for the host that is up (up arms it too)
#   deploy/cloud-mac/aws.sh status   what is up, and when each release step runs
#   deploy/cloud-mac/aws.sh down     take everything down now; the host itself only
#                                    once its 24 hours are over, else at its release time
#
# Everything it makes carries the tag Purpose=kiff-cloud-mac, and it finds what
# it made by that tag, so no state is kept on the machine that ran it.
#
# The network takes no inbound traffic: the instance sits in a private subnet
# with no public address, reaches out through a NAT gateway, and is driven over
# Systems Manager only (its role holds AmazonSSMManagedInstanceCore and nothing
# else). No SSH key is made and no port is open.
#
# The self-release is a set of one-time EventBridge Scheduler schedules that
# call EC2 directly and delete themselves once run:
#   allocation + 24 h 00 min   terminate the instance, delete the NAT gateway
#   allocation + 24 h 05 min   release the host
#   allocation + 24 h 35 min   release the host again (if the first was early),
#                              release the NAT's Elastic IP
#   allocation + 26 h 00 min   release the host a last time (if it was still
#                              being scrubbed after the instance ended)
# They live in their own schedule group, kiff-cloud-mac, and run as the role
# kiff-cloud-mac-release, which only that group's schedules can assume
# (Scheduler names the group, not the schedule, as the source) and which may only terminate,
# delete or release resources tagged Purpose=kiff-cloud-mac. What is left
# after that (the VPC, its subnets, route tables, gateway and security group,
# and the two roles) costs nothing; `down` removes it.
#
# xcode: the Xcode .xip is fetched from Apple once, by a person, and kept in a
# private bucket, so the Mac needs no Apple ID. Set
#   KIFF_MAC_XCODE_BUCKET   the bucket
#   KIFF_MAC_XCODE_KEY      the object, such as Xcode_27.2.xip
#   KIFF_MAC_XCODE_SHA256   its sha256, taken where it was downloaded
# The Mac fetches it through a link that expires in an hour, checks the sha256
# and that Apple signed it (chain to Apple Root CA), expands it, accepts the
# licence and downloads the iOS and watchOS platforms. The .xip is deleted on
# the Mac afterwards; the bucket keeps it for the next day.
set -euo pipefail

REGION=${KIFF_MAC_REGION:-eu-west-1}
AZ=${KIFF_MAC_AZ:-${REGION}a}
NAME=kiff-cloud-mac
RELEASE_ROLE=kiff-cloud-mac-release
GROUP=kiff-cloud-mac # the release steps' own schedule group
TAG="Key=Purpose,Value=$NAME"
CIDR=10.77.0.0/16
export AWS_PAGER=""
# The CLI by its path, not `command aws`: bash 3.2 (macOS's) exits on a failed
# `command` under set -e even where the caller tests it (`if`, `||`), so a
# lookup that may fail, such as "is the schedule group there yet", would end
# the script.
AWS_BIN=$(command -v aws) || { echo "the AWS CLI isn't installed" >&2; exit 1; }
aws() { "$AWS_BIN" --region "$REGION" "$@"; }
log() { echo "$(date -u +%H:%M:%SZ) $*" >&2; } # stderr, so a function can return a value on stdout
die() { echo "$*" >&2; exit 1; }
# One scratch directory for the run, gone however the run ends.
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
tagspec() { echo "ResourceType=$1,Tags=[{Key=Name,Value=$2},{$TAG}]"; }
# The account id is only ever read from the caller's identity.
ACCOUNT() { aws sts get-caller-identity --query Account --output text; }

# What is up, found by its tag.
host_id() { aws ec2 describe-hosts --filter "Name=tag:Purpose,Values=$NAME" "Name=state,Values=available,pending,under-assessment,permanent-failure" --query 'Hosts[0].HostId' --output text | grep -v '^None$' || true; }
instance_id() { aws ec2 describe-instances --filters "Name=tag:Purpose,Values=$NAME" "Name=instance-state-name,Values=pending,running,stopping,stopped" --query 'Reservations[0].Instances[0].InstanceId' --output text | grep -v '^None$' || true; }
vpc_id() { aws ec2 describe-vpcs --filters "Name=tag:Purpose,Values=$NAME" --query 'Vpcs[0].VpcId' --output text | grep -v '^None$' || true; }
nat_id() { aws ec2 describe-nat-gateways --filter "Name=tag:Purpose,Values=$NAME" "Name=state,Values=pending,available" --query 'NatGateways[0].NatGatewayId' --output text | grep -v '^None$' || true; }
eip_id() { aws ec2 describe-addresses --filters "Name=tag:Purpose,Values=$NAME" --query 'Addresses[0].AllocationId' --output text | grep -v '^None$' || true; }
allocated_at() { aws ec2 describe-hosts --host-ids "$1" --query 'Hosts[0].AllocationTime' --output text; }
# Seconds since the epoch, plus an offset in minutes, as Scheduler's at() wants it.
at_time() { python3 -c 'import datetime as d,sys;t=d.datetime.fromisoformat(sys.argv[1].replace("Z","+00:00"))+d.timedelta(minutes=int(sys.argv[2]));print(t.strftime("%Y-%m-%dT%H:%M:%S"))' "$1" "$2"; }
epoch() { python3 -c 'import datetime as d,sys;print(int(d.datetime.fromisoformat(sys.argv[1].replace("Z","+00:00")).timestamp()))' "$1"; }

# Runs a script as root on the instance over Systems Manager, waits for it,
# and prints its output. The script is piped to sh, never written to a path
# another user on the Mac could create or swap first.
ssm_run() { # instance, script file
  local i=$1 f=$2 b c s
  b=$(base64 < "$f" | tr -d '\n')
  c=$(aws ssm send-command --instance-ids "$i" --document-name AWS-RunShellScript --timeout-seconds 600 \
    --parameters "$(python3 -c 'import json,sys;print(json.dumps({"commands":["echo "+sys.argv[1]+" | base64 -d | sh"],"executionTimeout":["3600"]}))' "$b")" \
    --query Command.CommandId --output text)
  while :; do
    sleep 15
    s=$(aws ssm get-command-invocation --command-id "$c" --instance-id "$i" --query Status --output text 2>/dev/null || true)
    case "$s" in Success|Failed|Cancelled|TimedOut) break ;; esac
  done
  aws ssm get-command-invocation --command-id "$c" --instance-id "$i" --query StandardOutputContent --output text
  [ "$s" = Success ] || die "the step ended $s"
}

release_role() {
  local acct trust
  acct=$(ACCOUNT)
  # Only Scheduler, from this account, and only for the schedules in this
  # script's group: Scheduler gives the group's ARN as the source.
  trust="{
    \"Version\": \"2012-10-17\",
    \"Statement\": [{\"Effect\": \"Allow\", \"Principal\": {\"Service\": \"scheduler.amazonaws.com\"}, \"Action\": \"sts:AssumeRole\",
      \"Condition\": {\"StringEquals\": {\"aws:SourceAccount\": \"$acct\"},
        \"ArnEquals\": {\"aws:SourceArn\": \"arn:aws:scheduler:$REGION:$acct:schedule-group/$GROUP\"}}}]
  }"
  if aws iam get-role --role-name "$RELEASE_ROLE" >/dev/null 2>&1; then
    aws iam update-assume-role-policy --role-name "$RELEASE_ROLE" --policy-document "$trust"
  else
    aws iam create-role --role-name "$RELEASE_ROLE" --tags "$TAG" --assume-role-policy-document "$trust" >/dev/null
    log "created role $RELEASE_ROLE"
  fi
  aws iam put-role-policy --role-name "$RELEASE_ROLE" --policy-name release-the-mac-day --policy-document "{
    \"Version\": \"2012-10-17\",
    \"Statement\": [{\"Effect\": \"Allow\",
      \"Action\": [\"ec2:TerminateInstances\", \"ec2:DeleteNatGateway\", \"ec2:ReleaseAddress\", \"ec2:ReleaseHosts\"],
      \"Resource\": \"*\",
      \"Condition\": {\"StringEquals\": {\"aws:ResourceTag/Purpose\": \"$NAME\"}}}]
  }"
  sleep 10 # a new role takes a few seconds to be assumable
  echo "arn:aws:iam::$acct:role/$RELEASE_ROLE"
}

schedule() { # name, at, api, input json, role arn
  local f="$TMP/target-$1.json"
  python3 -c 'import json,sys;print(json.dumps({"Arn":"arn:aws:scheduler:::aws-sdk:ec2:"+sys.argv[1],"RoleArn":sys.argv[2],"Input":sys.argv[3],"RetryPolicy":{"MaximumRetryAttempts":10,"MaximumEventAgeInSeconds":3600}}))' "$3" "$5" "$4" > "$f"
  aws scheduler delete-schedule --group-name $GROUP --name "$1" >/dev/null 2>&1 || true
  aws scheduler create-schedule --group-name $GROUP --name "$1" --schedule-expression "at($2)" --schedule-expression-timezone UTC \
    --flexible-time-window Mode=OFF --action-after-completion DELETE --target "file://$f" >/dev/null
  log "  $2Z  $3 ($1)"
}

arm() {
  local h i n e t role
  h=$(host_id); [ -n "$h" ] || die "no $NAME host is up"
  i=$(instance_id); n=$(nat_id); e=$(eip_id); t=$(allocated_at "$h")
  aws scheduler get-schedule-group --name $GROUP >/dev/null 2>&1 ||
    aws scheduler create-schedule-group --name $GROUP --tags "$TAG" >/dev/null
  role=$(release_role)
  log "self-release for host allocated at $t:"
  [ -n "$i" ] && schedule "$NAME-terminate" "$(at_time "$t" 1440)" terminateInstances "{\"InstanceIds\":[\"$i\"]}" "$role"
  [ -n "$n" ] && schedule "$NAME-nat" "$(at_time "$t" 1440)" deleteNatGateway "{\"NatGatewayId\":\"$n\"}" "$role"
  schedule "$NAME-release" "$(at_time "$t" 1445)" releaseHosts "{\"HostIds\":[\"$h\"]}" "$role"
  schedule "$NAME-release-again" "$(at_time "$t" 1475)" releaseHosts "{\"HostIds\":[\"$h\"]}" "$role"
  schedule "$NAME-release-late" "$(at_time "$t" 1560)" releaseHosts "{\"HostIds\":[\"$h\"]}" "$role"
  [ -n "$e" ] && schedule "$NAME-eip" "$(at_time "$t" 1475)" releaseAddress "{\"AllocationId\":\"$e\"}" "$role"
  # A release the role may not make would fail without a trace, so ask IAM now.
  local denied
  denied=$(aws iam simulate-principal-policy --policy-source-arn "$role" \
    --action-names ec2:TerminateInstances ec2:DeleteNatGateway ec2:ReleaseAddress ec2:ReleaseHosts \
    --context-entries "ContextKeyName=aws:ResourceTag/Purpose,ContextKeyValues=$NAME,ContextKeyType=string" \
    --query 'EvaluationResults[?EvalDecision!=`allowed`].EvalActionName' --output text)
  [ -z "$denied" ] || die "the release role may not: $denied"
  log "the release role may make every step; check with status before the host's 24 hours end"
}

up() {
  [ -z "$(host_id)" ] || die "a $NAME host is already up: run status"
  [ -z "$(vpc_id)" ] || die "a $NAME network is left from an earlier day: run down first"
  local h v pub pri g rtp e n rtv sg ami i k
  h=$(aws ec2 allocate-hosts --instance-type mac2.metal --availability-zone "$AZ" --quantity 1 \
    --tag-specifications "$(tagspec dedicated-host $NAME)" --query 'HostIds[0]' --output text)
  log "host $h allocated at $(allocated_at "$h")"
  v=$(aws ec2 create-vpc --cidr-block $CIDR --tag-specifications "$(tagspec vpc $NAME)" --query Vpc.VpcId --output text)
  aws ec2 modify-vpc-attribute --vpc-id "$v" --enable-dns-hostnames
  pub=$(aws ec2 create-subnet --vpc-id "$v" --cidr-block 10.77.0.0/24 --availability-zone "$AZ" --tag-specifications "$(tagspec subnet $NAME-public)" --query Subnet.SubnetId --output text)
  pri=$(aws ec2 create-subnet --vpc-id "$v" --cidr-block 10.77.1.0/24 --availability-zone "$AZ" --tag-specifications "$(tagspec subnet $NAME-private)" --query Subnet.SubnetId --output text)
  g=$(aws ec2 create-internet-gateway --tag-specifications "$(tagspec internet-gateway $NAME)" --query InternetGateway.InternetGatewayId --output text)
  aws ec2 attach-internet-gateway --internet-gateway-id "$g" --vpc-id "$v"
  rtp=$(aws ec2 create-route-table --vpc-id "$v" --tag-specifications "$(tagspec route-table $NAME-public)" --query RouteTable.RouteTableId --output text)
  aws ec2 create-route --route-table-id "$rtp" --destination-cidr-block 0.0.0.0/0 --gateway-id "$g" >/dev/null
  aws ec2 associate-route-table --route-table-id "$rtp" --subnet-id "$pub" >/dev/null
  e=$(aws ec2 allocate-address --domain vpc --tag-specifications "$(tagspec elastic-ip $NAME-nat)" --query AllocationId --output text)
  n=$(aws ec2 create-nat-gateway --subnet-id "$pub" --allocation-id "$e" --tag-specifications "$(tagspec natgateway $NAME-nat)" --query NatGateway.NatGatewayId --output text)
  rtv=$(aws ec2 create-route-table --vpc-id "$v" --tag-specifications "$(tagspec route-table $NAME-private)" --query RouteTable.RouteTableId --output text)
  aws ec2 associate-route-table --route-table-id "$rtv" --subnet-id "$pri" >/dev/null
  sg=$(aws ec2 create-security-group --group-name $NAME --description "kiff cloud Mac: no inbound" --vpc-id "$v" \
    --tag-specifications "$(tagspec security-group $NAME)" --query GroupId --output text)
  log "network: no inbound rules, out through the NAT"
  if ! aws iam get-role --role-name $NAME >/dev/null 2>&1; then
    aws iam create-role --role-name $NAME --tags "$TAG" --assume-role-policy-document "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Principal\":{\"Service\":\"ec2.amazonaws.com\"},\"Action\":\"sts:AssumeRole\"}]}" >/dev/null
    aws iam attach-role-policy --role-name $NAME --policy-arn arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore
  fi
  if ! aws iam get-instance-profile --instance-profile-name $NAME >/dev/null 2>&1; then
    aws iam create-instance-profile --instance-profile-name $NAME --tags "$TAG" >/dev/null
    aws iam add-role-to-instance-profile --instance-profile-name $NAME --role-name $NAME
  fi
  aws ec2 wait nat-gateway-available --nat-gateway-ids "$n"
  aws ec2 create-route --route-table-id "$rtv" --destination-cidr-block 0.0.0.0/0 --nat-gateway-id "$n" >/dev/null
  log "NAT up, private route set"
  until [ "$(aws ec2 describe-hosts --host-ids "$h" --query 'Hosts[0].State' --output text)" = available ]; do sleep 10; done
  ami=$(aws ec2 describe-images --owners amazon --filters "Name=name,Values=${KIFF_MAC_AMI_NAME:-amzn-ec2-macos-27*}" 'Name=architecture,Values=arm64_mac' \
    --query 'sort_by(Images,&CreationDate)[-1].ImageId' --output text)
  for k in 1 2 3 4 5 6; do # the new instance profile can take a moment to be usable
    i=$(aws ec2 run-instances --image-id "$ami" --instance-type mac2.metal --placement "HostId=$h,Tenancy=host" \
      --subnet-id "$pri" --security-group-ids "$sg" --iam-instance-profile Name=$NAME --no-associate-public-ip-address \
      --metadata-options HttpTokens=required,HttpPutResponseHopLimit=1,HttpEndpoint=enabled \
      --block-device-mappings 'DeviceName=/dev/sda1,Ebs={VolumeSize=200,VolumeType=gp3,Encrypted=true}' \
      --tag-specifications "$(tagspec instance $NAME)" --query 'Instances[0].InstanceId' --output text 2>/dev/null) && break
    i=""; sleep 20
  done
  [ -n "$i" ] || die "the instance did not start: the host stays allocated, run arm, then down"
  log "instance up (image $ami)"
  arm
  log "waiting for Systems Manager to see the instance (10 to 20 minutes)"
  until [ "$(aws ssm describe-instance-information --filters "Key=InstanceIds,Values=$i" --query 'InstanceInformationList[0].PingStatus' --output text 2>/dev/null)" = Online ]; do sleep 30; done
  log "ready: next, deploy/cloud-mac/aws.sh xcode"
}

xcode() {
  local i b k sum url f
  i=$(instance_id); [ -n "$i" ] || die "no $NAME instance is up"
  b=${KIFF_MAC_XCODE_BUCKET:?set KIFF_MAC_XCODE_BUCKET}; k=${KIFF_MAC_XCODE_KEY:?set KIFF_MAC_XCODE_KEY}
  sum=${KIFF_MAC_XCODE_SHA256:?set KIFF_MAC_XCODE_SHA256}
  [[ $sum =~ ^[0-9a-f]{64}$ ]] || die "KIFF_MAC_XCODE_SHA256 is not a sha256"
  url=$(aws s3 presign "s3://$b/$k" --expires-in 3600)
  f="$TMP/xcode.sh"
  cat > "$f" <<EOS
set -u
D=/private/var/root/kiff-xip; W=/private/var/root/kiff-unxip; rm -rf \$D \$W; mkdir -p \$D \$W; X=\$D/xcode.xip
curl -fsS --retry 3 -o "\$X" '$url' || { echo 'fetch failed'; exit 1; }
echo "$sum  \$X" | shasum -a 256 -c - || { echo 'sha256 differs: stop'; exit 1; }
pkgutil --check-signature "\$X" | grep -q 'Status: signed Apple Software' || { echo 'not signed by Apple: stop'; exit 1; }
pkgutil --check-signature "\$X" | grep -q 'Apple Root CA' || { echo 'not chained to Apple Root CA: stop'; exit 1; }
cd \$W && TMPDIR=\$W /usr/bin/xip --expand "\$X" | tail -2
[ -d \$W/Xcode.app ] || { echo 'no Xcode.app after expanding: stop'; exit 1; }
V=\$(defaults read \$W/Xcode.app/Contents/Info CFBundleShortVersionString)
rm -rf /Applications/Xcode-\$V.app; mv \$W/Xcode.app /Applications/Xcode-\$V.app; chown -R root:wheel /Applications/Xcode-\$V.app
ln -sfn /Applications/Xcode-\$V.app /Applications/Xcode_\$V.app
cd /; rm -rf \$D \$W
xcode-select -s /Applications/Xcode-\$V.app/Contents/Developer
xcodebuild -license accept && /usr/sbin/DevToolsSecurity -enable
xcodebuild -runFirstLaunch 2>&1 | tail -1
for p in iOS watchOS; do xcodebuild -downloadPlatform \$p 2>&1 | tr '\r' '\n' | grep -vE '[0-9.]+% \(' | tail -1; done
xcodebuild -version; xcodebuild -showsdks | grep -E 'iphoneos|watchos|macosx'
df -h / | tail -1
EOS
  log "installing Xcode on the instance (30 to 60 minutes)"
  ssm_run "$i" "$f"
}

status() {
  local h i t names n
  h=$(host_id); i=$(instance_id)
  if [ -n "$h" ]; then
    t=$(allocated_at "$h")
    echo "host: $(aws ec2 describe-hosts --host-ids "$h" --query 'Hosts[0].State' --output text), allocated ${t}, its 24 hours end $(at_time "$t" 1440)Z"
  else
    echo "host: none"
  fi
  if [ -n "$i" ]; then echo "instance: $(aws ec2 describe-instances --instance-ids "$i" --query 'Reservations[0].Instances[0].State.Name' --output text)"; else echo "instance: none"; fi
  echo "network: $([ -n "$(vpc_id)" ] && echo up || echo none), NAT: $([ -n "$(nat_id)" ] && echo up || echo none)"
  names=$(aws scheduler list-schedules --group-name $GROUP --query 'Schedules[].Name' --output text 2>/dev/null || true)
  [ -n "$names" ] || { echo "release steps: none armed"; return 0; }
  for n in $names; do echo "release step: $n, $(aws scheduler get-schedule --group-name $GROUP --name "$n" --query ScheduleExpression --output text) UTC"; done
}

down() {
  local h i n e v t s a r g sg sub roles keep=""
  h=$(host_id); i=$(instance_id); n=$(nat_id); e=$(eip_id); v=$(vpc_id)
  if [ -n "$i" ]; then
    aws ec2 terminate-instances --instance-ids "$i" >/dev/null; aws ec2 wait instance-terminated --instance-ids "$i"; log "instance terminated"
  fi
  if [ -n "$h" ]; then
    t=$(allocated_at "$h")
    if [ "$(date -u +%s)" -ge $(( $(epoch "$t") + 86400 + 60 )) ]; then
      r=$(aws ec2 release-hosts --host-ids "$h" --query 'Unsuccessful[].Error.Message' --output text)
      [ -z "$r" ] || [ "$r" = None ] || die "the host was not released: $r"
      log "host released"
    else
      keep=1; log "the host's 24 hours end $(at_time "$t" 1440)Z: its release steps stay armed"
    fi
  fi
  for s in $(aws scheduler list-schedules --group-name $GROUP --query 'Schedules[].Name' --output text 2>/dev/null || true); do
    case "$s" in $NAME-release|$NAME-release-again|$NAME-release-late) [ -n "$keep" ] && continue ;; esac
    aws scheduler delete-schedule --group-name $GROUP --name "$s"
  done
  if [ -n "$n" ]; then aws ec2 delete-nat-gateway --nat-gateway-id "$n" >/dev/null; aws ec2 wait nat-gateway-deleted --nat-gateway-ids "$n"; log "NAT deleted"; fi
  [ -n "$e" ] && aws ec2 release-address --allocation-id "$e" && log "Elastic IP released"
  if [ -n "$v" ]; then
    for g in $(aws ec2 describe-internet-gateways --filters "Name=attachment.vpc-id,Values=$v" --query 'InternetGateways[].InternetGatewayId' --output text); do
      aws ec2 detach-internet-gateway --internet-gateway-id "$g" --vpc-id "$v"; aws ec2 delete-internet-gateway --internet-gateway-id "$g"
    done
    for r in $(aws ec2 describe-route-tables --filters "Name=vpc-id,Values=$v" --query 'RouteTables[?!(Associations[?Main])].RouteTableId' --output text); do
      for a in $(aws ec2 describe-route-tables --route-table-ids "$r" --query 'RouteTables[0].Associations[].RouteTableAssociationId' --output text); do aws ec2 disassociate-route-table --association-id "$a"; done
      aws ec2 delete-route-table --route-table-id "$r"
    done
    for sub in $(aws ec2 describe-subnets --filters "Name=vpc-id,Values=$v" --query 'Subnets[].SubnetId' --output text); do
      for a in 1 2 3 4 5 6; do aws ec2 delete-subnet --subnet-id "$sub" 2>/dev/null && break; sleep 20; done
    done
    for sg in $(aws ec2 describe-security-groups --filters "Name=vpc-id,Values=$v" "Name=group-name,Values=$NAME" --query 'SecurityGroups[].GroupId' --output text); do aws ec2 delete-security-group --group-id "$sg"; done
    aws ec2 delete-vpc --vpc-id "$v"; log "network deleted"
  fi
  if aws iam get-instance-profile --instance-profile-name $NAME >/dev/null 2>&1; then
    aws iam remove-role-from-instance-profile --instance-profile-name $NAME --role-name $NAME 2>/dev/null || true
    aws iam delete-instance-profile --instance-profile-name $NAME
  fi
  # The release role stays while the host's release steps are armed.
  roles=$NAME; [ -n "$keep" ] || roles="$NAME $RELEASE_ROLE"
  for r in $roles; do
    aws iam get-role --role-name "$r" >/dev/null 2>&1 || continue
    for a in $(aws iam list-role-policies --role-name "$r" --query 'PolicyNames[]' --output text); do aws iam delete-role-policy --role-name "$r" --policy-name "$a"; done
    for a in $(aws iam list-attached-role-policies --role-name "$r" --query 'AttachedPolicies[].PolicyArn' --output text); do aws iam detach-role-policy --role-name "$r" --policy-arn "$a"; done
    aws iam delete-role --role-name "$r"; log "role $r deleted"
  done
  [ -n "$keep" ] || aws scheduler delete-schedule-group --name $GROUP >/dev/null 2>&1 || true
  status
}

case "${1:-}" in
  up|xcode|arm|status|down) "$1" ;;
  *) sed -n '2,13p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac
