#!/usr/bin/env bash
# android-test: one host in the test AWS account that runs the Android
# emulator at hardware speed, for tries by hand on our own test accounts, so
# they no longer take turns on a shared laptop.
#
#   deploy/android-test/aws.sh plan                       what it would make (default)
#   ANDROID_TEST_APPLY=1 deploy/android-test/aws.sh up    make or update it
#   deploy/android-test/aws.sh start | stop               start or stop the host
#   deploy/android-test/aws.sh forward                    adb on this machine's localhost:5555, through Session Manager
#   deploy/android-test/aws.sh status                     what exists, and whether it runs
#   ANDROID_TEST_APPLY=1 deploy/android-test/aws.sh access    the role a tester's key may take: forward and start/stop, nothing else
#   ANDROID_TEST_APPLY=1 deploy/android-test/aws.sh down  take it all away, its disk too
#
# Every call runs in the test account alone: ANDROID_TEST_ACCOUNT names it,
# and the script refuses any other account it finds itself in.
#
# What it makes, in eu-west-1, in the test account's default network:
# - the host `android-test`: a c8i.xlarge (4 vCPU, 8 GB) with nested
#   virtualization on, so the emulator has KVM; Ubuntu 24.04; a 64 GB disk kept
#   across stops, so a phone's sign-ins survive; IMDSv2 only; a public address
#   for its own way out, and its group lets nothing in. It's reached by
#   Session Manager alone.
# - its group `android-test`: no rule in at all.
# - its role `android-test`: Session Manager's managed policy, nothing else:
#   no secret, no bucket.
# - its user-data installs the Android command-line tools (a pinned release,
#   checked against Google's published SHA-1), the emulator, platform-tools
#   and Android 14's Google Play x86_64 image, makes one phone like today's
#   desk phone (1080x2400, 420 dpi) and runs it headless as a service, its
#   adb on localhost alone. A timer stops the host after an hour with no adb
#   client and no emulator activity.
# - `access`: a session document `android-test-adb` that forwards adb's port
#   and no other (its port is fixed in the document, not a parameter), and the
#   role `android-test-tester`, which a tester's key in this account may take:
#   ssm:StartSession on this one host with that document alone, and ec2:StartInstances and
#   StopInstances on this one host. No shell, no other host, no S3, no
#   secret. The key itself is made by a person, never by this script.
#
# Cost (eu-west-1 list prices, on demand): the host $0.2011/h while it runs
# (8 hours a day ≈ $49 a month); its 64 GB disk ≈ $5.63 a month and its
# public address ≈ $3.65 a month, stopped or not. Nested virtualization
# costs nothing more.
set -euo pipefail

REGION=${ANDROID_TEST_REGION:-eu-west-1}
APPLY=${ANDROID_TEST_APPLY:-}
ACCOUNT=${ANDROID_TEST_ACCOUNT:-}
NAME=android-test
TESTER=android-test-tester
ADB_DOC=android-test-adb
INSTANCE_TYPE=c8i.xlarge
DISK_GB=64
ADB_PORT=5555
CMDLINE_TOOLS=commandlinetools-linux-17093898_latest.zip
CMDLINE_TOOLS_SHA1=004febf4fc1c08a429c3a8bb9811ce5b48c69652
SYSTEM_IMAGE="system-images;android-34;google_apis_playstore;x86_64"
TAG_KEY=Purpose
export AWS_PAGER=""
AWS_BIN=$(command -v aws) || { echo "the AWS CLI isn't installed" >&2; exit 1; }
aws() { "$AWS_BIN" --region "$REGION" "$@"; }
log() { echo "$(date -u +%H:%M:%SZ) $*" >&2; }
die() { echo "$*" >&2; exit 1; }
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
do_() { if [ -n "$APPLY" ]; then "$@"; else log "would: ${*:1:4} …"; fi; }
none() { [ -z "$1" ] || [ "$1" = None ]; }

# Nested virtualization is an option of AWS CLI 2.33 and later.
cli=$("$AWS_BIN" --version 2>&1 | sed -E 's|^aws-cli/([0-9]+)\.([0-9]+).*|\1 \2|')
read -r major minor <<<"$cli"
{ [ "$major" -gt 2 ] || { [ "$major" = 2 ] && [ "$minor" -ge 33 ]; }; } || die "AWS CLI 2.33 or later is needed for nested virtualization (this one: $("$AWS_BIN" --version 2>&1 | cut -d' ' -f1))"

[ -n "$ACCOUNT" ] || die "ANDROID_TEST_ACCOUNT is not set: the test account's id, the only one this runs in"
[[ "$ACCOUNT" =~ ^[0-9]{12}$ ]] || die "ANDROID_TEST_ACCOUNT must be a 12-digit account id"
here=$(aws sts get-caller-identity --query Account --output text) || die "no AWS credentials"
[ "$here" = "$ACCOUNT" ] || die "these credentials are for another account, not the test account; refusing"

default_vpc() { aws ec2 describe-vpcs --filters Name=is-default,Values=true --query 'Vpcs[0].VpcId' --output text; }
sg_id() { aws ec2 describe-security-groups --filters "Name=vpc-id,Values=$1" "Name=group-name,Values=$NAME" --query 'SecurityGroups[0].GroupId' --output text; }
host_id() {
	aws ec2 describe-instances --filters "Name=tag:Name,Values=$NAME" "Name=instance-state-name,Values=pending,running,stopping,stopped" \
		--query 'Reservations[0].Instances[0].InstanceId' --output text
}

user_data() {
	cat <<USERDATA
#!/bin/bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
apt-get update -q
apt-get install -y -q openjdk-17-jre-headless unzip qemu-kvm libpulse0 libgl1 libnss3 libxcomposite1 libxcursor1 libxdamage1 libxi6 libxtst6 libasound2t64
useradd --system --create-home --home-dir /opt/android --groups kvm android || true
cd /tmp
curl -fsSLo tools.zip "https://dl.google.com/android/repository/${CMDLINE_TOOLS}"
echo "${CMDLINE_TOOLS_SHA1}  tools.zip" | sha1sum -c -
install -d -o android -g android /opt/android/sdk/cmdline-tools
unzip -q tools.zip -d /tmp/ct && mv /tmp/ct/cmdline-tools /opt/android/sdk/cmdline-tools/latest && rm -rf tools.zip /tmp/ct
chown -R android:android /opt/android
S=/opt/android/sdk/cmdline-tools/latest/bin/sdkmanager
sudo -u android bash -c "yes | \$S --sdk_root=/opt/android/sdk --licenses >/dev/null"
sudo -u android \$S --sdk_root=/opt/android/sdk "platform-tools" "emulator" "${SYSTEM_IMAGE}"
sudo -u android bash -c "echo no | ANDROID_SDK_ROOT=/opt/android/sdk /opt/android/sdk/cmdline-tools/latest/bin/avdmanager create avd -n desk -k '${SYSTEM_IMAGE}' -d pixel_6"
C=/opt/android/.android/avd/desk.avd/config.ini
sed -i -e 's/^hw.lcd.width=.*/hw.lcd.width=1080/' -e 's/^hw.lcd.height=.*/hw.lcd.height=2400/' -e 's/^hw.lcd.density=.*/hw.lcd.density=420/' \$C
printf 'hw.ramSize=4096\nhw.cpu.ncore=4\nhw.keyboard=yes\nhw.fingerprint=yes\ndisk.dataPartition.size=16G\n' >> \$C
# The phone, headless; adb listens on the host's localhost alone (the emulator's own ports bind 127.0.0.1).
cat > /etc/systemd/system/android-desk.service <<'UNIT'
[Unit]
Description=the test phone (Android emulator, headless)
After=network-online.target
[Service]
User=android
Environment=ANDROID_SDK_ROOT=/opt/android/sdk
ExecStart=/opt/android/sdk/emulator/emulator -avd desk -no-window -no-audio -no-boot-anim -gpu swiftshader_indirect -accel on -ports 5554,${ADB_PORT}
Restart=on-failure
[Install]
WantedBy=multi-user.target
UNIT
# An hour with no adb client connected stops the host; its disk is kept.
cat > /usr/local/bin/android-idle-stop <<'IDLE'
#!/bin/bash
f=/var/lib/android-idle; now=\$(date +%s)
if ss -Htn state established "( sport = :${ADB_PORT} )" | grep -q .; then echo \$now > \$f; exit 0; fi
[ -f \$f ] || echo \$now > \$f
[ \$(( now - \$(cat \$f) )) -ge 3600 ] && { rm -f \$f; shutdown -h now; }
exit 0
IDLE
chmod 0755 /usr/local/bin/android-idle-stop
printf '[Unit]\nDescription=stop the host after an hour with no adb client\n[Service]\nType=oneshot\nExecStart=/usr/local/bin/android-idle-stop\n' > /etc/systemd/system/android-idle-stop.service
printf '[Unit]\nDescription=check for an adb client every 5 minutes\n[Timer]\nOnBootSec=10min\nOnUnitActiveSec=5min\n[Install]\nWantedBy=timers.target\n' > /etc/systemd/system/android-idle-stop.timer
systemctl daemon-reload
systemctl enable --now android-desk.service android-idle-stop.timer
USERDATA
}

up() {
	local vpc; vpc=$(default_vpc); none "$vpc" && die "no default network in this account"
	local sg; sg=$(sg_id "$vpc")
	if none "$sg"; then
		do_ aws ec2 create-security-group --vpc-id "$vpc" --group-name "$NAME" --description "the Android test host: nothing in" \
			--tag-specifications "ResourceType=security-group,Tags=[{Key=Name,Value=$NAME},{Key=$TAG_KEY,Value=$NAME}]" >/dev/null
		sg=$(sg_id "$vpc")
	fi
	if ! none "$sg"; then
		local n; n=$(aws ec2 describe-security-group-rules --filters "Name=group-id,Values=$sg" --query 'SecurityGroupRules[?IsEgress==`false`] | length(@)' --output text)
		[ "$n" = 0 ] || die "group $sg lets something in; the host takes nothing in. Remove that rule first."
	fi
	if ! aws iam get-role --role-name "$NAME" >/dev/null 2>&1; then
		do_ aws iam create-role --role-name "$NAME" --tags "Key=$TAG_KEY,Value=$NAME" \
			--assume-role-policy-document '{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"ec2.amazonaws.com"},"Action":"sts:AssumeRole"}]}' >/dev/null
		do_ aws iam attach-role-policy --role-name "$NAME" --policy-arn arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore
	fi
	if ! aws iam get-instance-profile --instance-profile-name "$NAME" >/dev/null 2>&1; then
		do_ aws iam create-instance-profile --instance-profile-name "$NAME" >/dev/null
		do_ aws iam add-role-to-instance-profile --instance-profile-name "$NAME" --role-name "$NAME"
	fi
	local id; id=$(host_id)
	if none "$id"; then
		local ami; ami=$(aws ssm get-parameter --name /aws/service/canonical/ubuntu/server/24.04/stable/current/amd64/hvm/ebs-gp3/ami-id --query Parameter.Value --output text)
		local subnet; subnet=$(aws ec2 describe-subnets --filters "Name=vpc-id,Values=$vpc" Name=default-for-az,Values=true --query 'Subnets[0].SubnetId' --output text)
		user_data > "$TMP/user-data.sh"
		do_ aws ec2 run-instances --image-id "$ami" --instance-type "$INSTANCE_TYPE" --subnet-id "$subnet" \
			--security-group-ids "$sg" --iam-instance-profile "Name=$NAME" --associate-public-ip-address \
			--cpu-options NestedVirtualization=enabled --instance-initiated-shutdown-behavior stop \
			--metadata-options HttpTokens=required,HttpEndpoint=enabled,HttpPutResponseHopLimit=1 \
			--block-device-mappings "DeviceName=/dev/sda1,Ebs={VolumeSize=$DISK_GB,VolumeType=gp3,Encrypted=true,DeleteOnTermination=true}" \
			--user-data "file://$TMP/user-data.sh" \
			--tag-specifications "ResourceType=instance,Tags=[{Key=Name,Value=$NAME},{Key=$TAG_KEY,Value=$NAME}]" >/dev/null
	fi
	[ -n "$APPLY" ] || log "nothing changed: set ANDROID_TEST_APPLY=1 to make it"
	status
}

adb_document() {
	cat <<DOC
{"schemaVersion":"1.0","description":"Forward adb's port on the Android test host, and no other",
 "sessionType":"Port",
 "parameters":{"localPortNumber":{"type":"String","default":"${ADB_PORT}","allowedPattern":"^[0-9]{1,5}\$"}},
 "properties":{"portNumber":"${ADB_PORT}","type":"LocalPortForwarding","localPortNumber":"{{ localPortNumber }}"}}
DOC
}

access() {
	local id; id=$(host_id); none "$id" && die "no host: run up first"
	local arn="arn:aws:ec2:${REGION}:${ACCOUNT}:instance/${id}"
	adb_document > "$TMP/adb-doc.json"
	if aws ssm describe-document --name "$ADB_DOC" >/dev/null 2>&1; then
		do_ aws ssm update-document --name "$ADB_DOC" --document-version '$LATEST' --content "file://$TMP/adb-doc.json" >/dev/null 2>&1 || true
		do_ aws ssm update-document-default-version --name "$ADB_DOC" --document-version '$LATEST' >/dev/null 2>&1 || true
	else
		do_ aws ssm create-document --name "$ADB_DOC" --document-type Session --document-format JSON \
			--content "file://$TMP/adb-doc.json" --tags "Key=$TAG_KEY,Value=$NAME" >/dev/null
	fi
	cat > "$TMP/tester.json" <<POLICY
{"Version":"2012-10-17","Statement":[
 {"Sid":"ThisHostOnly","Effect":"Allow","Action":"ssm:StartSession","Resource":"$arn",
  "Condition":{"BoolIfExists":{"ssm:SessionDocumentAccessCheck":"true"}}},
 {"Sid":"AdbDocumentOnly","Effect":"Allow","Action":"ssm:StartSession",
  "Resource":"arn:aws:ssm:${REGION}:${ACCOUNT}:document/${ADB_DOC}"},
 {"Sid":"EndOwnSessions","Effect":"Allow","Action":["ssm:TerminateSession","ssm:ResumeSession"],"Resource":"arn:aws:ssm:*:*:session/\${aws:userid}-*"},
 {"Sid":"StartStopThisHost","Effect":"Allow","Action":["ec2:StartInstances","ec2:StopInstances"],"Resource":"$arn"},
 {"Sid":"SeeThisHost","Effect":"Allow","Action":"ec2:DescribeInstances","Resource":"*"}
]}
POLICY
	if ! aws iam get-role --role-name "$TESTER" >/dev/null 2>&1; then
		do_ aws iam create-role --role-name "$TESTER" --tags "Key=$TAG_KEY,Value=$NAME" \
			--assume-role-policy-document "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Principal\":{\"AWS\":\"arn:aws:iam::${ACCOUNT}:root\"},\"Action\":\"sts:AssumeRole\",\"Condition\":{\"StringEquals\":{\"aws:PrincipalTag/android-tester\":\"true\"}}}]}" >/dev/null
	fi
	do_ aws iam put-role-policy --role-name "$TESTER" --policy-name "$TESTER" --policy-document "file://$TMP/tester.json"
	log "a tester's key (made by a person, tagged android-tester=true) takes $TESTER; its one session document $ADB_DOC forwards port $ADB_PORT alone"
}

forward() {
	local id; id=$(host_id); none "$id" && die "no host: run up first"
	aws ssm start-session --target "$id" --document-name "$ADB_DOC" --parameters "localPortNumber=$ADB_PORT"
}

start() { local id; id=$(host_id); none "$id" && die "no host"; aws ec2 start-instances --instance-ids "$id" >/dev/null; aws ec2 wait instance-running --instance-ids "$id"; status; }
stop() { local id; id=$(host_id); none "$id" && die "no host"; aws ec2 stop-instances --instance-ids "$id" >/dev/null; status; }

status() {
	local id; id=$(host_id)
	echo "host: $(none "$id" && echo none || aws ec2 describe-instances --instance-ids "$id" --query 'Reservations[0].Instances[0].[InstanceType,State.Name]' --output text)"
	echo "tester role: $(aws iam get-role --role-name "$TESTER" --query Role.RoleName --output text 2>/dev/null || echo none)"
}

down() {
	[ -n "$APPLY" ] || { log "would take the Android test host away, its disk too (ANDROID_TEST_APPLY=1 to do it)"; status; return; }
	local id; id=$(host_id)
	none "$id" || { aws ec2 terminate-instances --instance-ids "$id" >/dev/null; aws ec2 wait instance-terminated --instance-ids "$id"; }
	aws iam delete-role-policy --role-name "$TESTER" --policy-name "$TESTER" 2>/dev/null || true
	aws iam delete-role --role-name "$TESTER" 2>/dev/null || true
	aws ssm delete-document --name "$ADB_DOC" 2>/dev/null || true
	aws iam remove-role-from-instance-profile --instance-profile-name "$NAME" --role-name "$NAME" 2>/dev/null || true
	aws iam delete-instance-profile --instance-profile-name "$NAME" 2>/dev/null || true
	aws iam detach-role-policy --role-name "$NAME" --policy-arn arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore 2>/dev/null || true
	aws iam delete-role --role-name "$NAME" 2>/dev/null || true
	local vpc sg; vpc=$(default_vpc); sg=$(sg_id "$vpc"); none "$sg" || aws ec2 delete-security-group --group-id "$sg" 2>/dev/null || true
	log "the Android test host is taken away; delete the tester's key the same day"
	status
}

cmd=${1:-plan}; shift || true
case "$cmd" in
plan) APPLY=""; up ;;
up) up ;;
access) access ;;
forward) forward ;;
start) start ;;
stop) stop ;;
status) status ;;
down) down ;;
*) die "usage: $0 <plan, up, start, stop, forward, status, access or down>" ;;
esac
