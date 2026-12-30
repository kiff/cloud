#!/usr/bin/env bash
# kiff-test: the test stack's own KIFF, in the test AWS account, so a try runs
# on the test stack (its tafs cloud, planque and engine, and this KIFF) and
# production keeps only the one look that counts. The same programs as
# production's, deployed by scripts/deploy.sh with KIFF_ENV=teststack: only
# their keys, data and addresses differ.
#
#   deploy/kiff-test/aws.sh plan                  what it would make or change (default)
#   KIFF_TEST_APPLY=1 deploy/kiff-test/aws.sh up  make or update it all
#   deploy/kiff-test/aws.sh keys                  make the test KIFF's own keys, once, into its secret
#   deploy/kiff-test/aws.sh deploy [deploy.sh flags]   deploy a build to it (scripts/deploy.sh)
#   deploy/kiff-test/aws.sh status                what exists, and its three names
#   KIFF_TEST_APPLY=1 deploy/kiff-test/aws.sh down     take it all away (the database with no final snapshot)
#
# Every call runs in the test account alone: KIFF_TEST_ACCOUNT names it, and
# the script refuses any other account it finds itself in.
#
# What it makes, in eu-west-1, in the test account's `planque-browser`
# network (its two private subnets and its NAT gateway, which are there
# already; no rule here names that network's range or a subnet's):
# - the box `kiff-test-box`: a t4g.small, Amazon Linux 2023, in a private
#   subnet, no public address, IMDSv2 only, reached by Session Manager and
#   S3 alone (scripts/deploy.sh's way). Its user-data installs Caddy (a pinned
#   release, checked against its published SHA-512) and the CloudWatch agent;
#   deploy.sh installs the rest on every deploy.
# - its security group `kiff-test-box`: in from CloudFront's VPC-origin group
#   alone, on port 80; nothing else in.
# - the database `kiff-test-pg`: RDS PostgreSQL 16, db.t4g.micro, 20 GB,
#   single zone, no public address, its master password made and kept by RDS
#   (a secret of its own, new, never production's). It starts empty: the
#   API's migrations make its tables. Its group `kiff-test-pg` lets in the
#   box's group alone, on 5432.
# - the bucket `kiff-test-deploy-staging-<account>`: deploy.sh's staging,
#   private, encrypted, its objects kept 30 days.
# - the role `kiff-test-box` and its instance profile: Session Manager's
#   managed policy, and reads of the test KIFF's own secrets by their path
#   (`kiff-test/*`) and the database's own, the staging bucket, and writes
#   to log groups under `/kiff-test/`. Nothing of production's: no name,
#   ARN or wildcard of it. The shared network's endpoints aren't touched.
# - CloudFront: one VPC origin for the box, and three distributions, one per
#   name, each `<id>.cloudfront.net` with AWS's own certificate: the API, the
#   gateway (MCP) and KIFF's web (sign-in, devices, dashboard). Each forwards
#   the viewer's Host and CloudFront-Viewer-Address and caches nothing.
# - the secret `kiff-test/app`: KIFF's one secret, its named values; `keys`
#   fills the ones made here, and the Clerk development instance's key is put
#   in by a person (never printed).
#
# Cost (eu-west-1 list prices, on demand): the box $0.0184/h (≈ $13.43/mo)
# and its 20 GB disk (≈ $1.76/mo); the database $0.017/h (≈ $12.41/mo) and
# its 20 GB (≈ $2.54/mo); two secrets (≈ $0.80/mo); CloudFront and its VPC
# origin have no fixed charge. ≈ $31 a month, plus the shared NAT's data at
# $0.048/GB.
set -euo pipefail

REGION=${KIFF_TEST_REGION:-eu-west-1}
APPLY=${KIFF_TEST_APPLY:-}
ACCOUNT=${KIFF_TEST_ACCOUNT:-}
NET_NAME=${KIFF_TEST_NETWORK:-planque-browser}
NAME=kiff-test
BOX=kiff-test-box
DB=kiff-test-pg
SECRET=kiff-test/app
INSTANCE_TYPE=t4g.small
DB_CLASS=db.t4g.micro
DB_ENGINE_VERSION=16
CADDY_VERSION=2.11.9
CADDY_SHA512=9e5e76d7888542924de2c25353ae87c5f77e2a22c5b1198633cae13688922282e05383d142599205c88d8d80eee5e967d291214d7abce4835329a191b20dd6e0
CACHING_DISABLED=4135ea2d-6df8-44a3-9df3-4b5a84be39ad
TAG_KEY=Purpose
export AWS_PAGER=""
HERE=$(cd "$(dirname "$0")" && pwd)
REPO_ROOT=$(cd "$HERE/../.." && pwd)
AWS_BIN=$(command -v aws) || { echo "the AWS CLI isn't installed" >&2; exit 1; }
aws() { "$AWS_BIN" --region "$REGION" "$@"; }
log() { echo "$(date -u +%H:%M:%SZ) $*" >&2; }
die() { echo "$*" >&2; exit 1; }
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
# Run a change, or say what it would be.
do_() { if [ -n "$APPLY" ]; then "$@"; else log "would: ${*:1:4} …"; fi; }
none() { [ -z "$1" ] || [ "$1" = None ]; }

# ─── the account ──────────────────────────────────────────────────
[ -n "$ACCOUNT" ] || die "KIFF_TEST_ACCOUNT is not set: the test account's id, the only one this runs in"
[[ "$ACCOUNT" =~ ^[0-9]{12}$ ]] || die "KIFF_TEST_ACCOUNT must be a 12-digit account id"
here=$(aws sts get-caller-identity --query Account --output text) || die "no AWS credentials"
[ "$here" = "$ACCOUNT" ] || die "these credentials are for another account, not the test account; refusing"
BUCKET="kiff-test-deploy-staging-${ACCOUNT}"

# ─── the network, found by its name ───────────────────────────────
vpc_id() { aws ec2 describe-vpcs --filters "Name=tag:Name,Values=$NET_NAME" --query 'Vpcs[0].VpcId' --output text; }
private_subnets() {
	aws ec2 describe-subnets --filters "Name=vpc-id,Values=$1" "Name=tag:Name,Values=${NET_NAME}-private-*" \
		--query 'Subnets[].SubnetId' --output text
}
sg_id() { aws ec2 describe-security-groups --filters "Name=vpc-id,Values=$1" "Name=group-name,Values=$2" --query 'SecurityGroups[0].GroupId' --output text; }
box_id() {
	aws ec2 describe-instances --filters "Name=tag:Name,Values=$BOX" "Name=instance-state-name,Values=pending,running,stopping,stopped" \
		--query 'Reservations[0].Instances[0].InstanceId' --output text
}
vpc_origin_id() { aws cloudfront list-vpc-origins --query "VpcOriginList.Items[?Name=='$BOX'].Id | [0]" --output text 2>/dev/null || echo None; }
# The distribution for one of the three, found by its comment.
dist_id() { aws cloudfront list-distributions --query "DistributionList.Items[?Comment=='$NAME $1'].Id | [0]" --output text; }
dist_host() { aws cloudfront list-distributions --query "DistributionList.Items[?Comment=='$NAME $1'].DomainName | [0]" --output text; }

# ─── up ───────────────────────────────────────────────────────────
ensure_sg() { # vpc name description → id
	local id; id=$(sg_id "$1" "$2")
	if none "$id"; then
		do_ aws ec2 create-security-group --vpc-id "$1" --group-name "$2" --description "$3" \
			--tag-specifications "ResourceType=security-group,Tags=[{Key=Name,Value=$2},{Key=$TAG_KEY,Value=$NAME}]" >/dev/null
		id=$(sg_id "$1" "$2")
		# A new group lets everything out; the box's and the database's are narrowed by role, not by egress, as production's.
	fi
	echo "$id"
}

# In from one group alone, by its id; never from an address.
ensure_ingress() { # group port from-group
	none "$1" && return 0; none "$3" && return 0
	local have
	have=$(aws ec2 describe-security-group-rules --filters "Name=group-id,Values=$1" \
		--query "SecurityGroupRules[?IsEgress==\`false\` && FromPort==\`$2\` && ReferencedGroupInfo.GroupId=='$3'] | length(@)" --output text)
	[ "$have" != 0 ] && return 0
	do_ aws ec2 authorize-security-group-ingress --group-id "$1" \
		--ip-permissions "IpProtocol=tcp,FromPort=$2,ToPort=$2,UserIdGroupPairs=[{GroupId=$3}]" >/dev/null
}

# No rule in by an address: one found is a hand edit, and the run stops on it.
refuse_cidr_rules() { # group
	none "$1" && return 0
	local n
	n=$(aws ec2 describe-security-group-rules --filters "Name=group-id,Values=$1" \
		--query 'SecurityGroupRules[?IsEgress==`false` && (CidrIpv4!=null || CidrIpv6!=null || PrefixListId!=null)] | length(@)' --output text)
	[ "$n" = 0 ] || die "group $1 lets something in by an address or a list; only another group may be named. Remove that rule first."
}

ensure_role() {
	if ! aws iam get-role --role-name "$BOX" >/dev/null 2>&1; then
		do_ aws iam create-role --role-name "$BOX" --tags "Key=$TAG_KEY,Value=$NAME" \
			--assume-role-policy-document '{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"ec2.amazonaws.com"},"Action":"sts:AssumeRole"}]}' >/dev/null
		do_ aws iam attach-role-policy --role-name "$BOX" --policy-arn arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore
	fi
	local db_secret; db_secret=$(aws rds describe-db-instances --db-instance-identifier "$DB" --query 'DBInstances[0].MasterUserSecret.SecretArn' --output text 2>/dev/null || echo None)
	local reads="\"arn:aws:secretsmanager:${REGION}:${ACCOUNT}:secret:${NAME}/*\""
	none "$db_secret" || reads="$reads,\"$db_secret\""
	cat > "$TMP/box-policy.json" <<POLICY
{"Version":"2012-10-17","Statement":[
 {"Sid":"OwnSecrets","Effect":"Allow","Action":["secretsmanager:GetSecretValue","secretsmanager:DescribeSecret"],"Resource":[$reads]},
 {"Sid":"Staging","Effect":"Allow","Action":["s3:GetObject","s3:ListBucket"],"Resource":["arn:aws:s3:::${BUCKET}","arn:aws:s3:::${BUCKET}/*"]},
 {"Sid":"OwnLogs","Effect":"Allow","Action":["logs:CreateLogGroup","logs:CreateLogStream","logs:PutLogEvents","logs:DescribeLogStreams","logs:PutRetentionPolicy"],"Resource":["arn:aws:logs:${REGION}:${ACCOUNT}:log-group:/${NAME}/*"]}
]}
POLICY
	do_ aws iam put-role-policy --role-name "$BOX" --policy-name "$BOX" --policy-document "file://$TMP/box-policy.json"
	if ! aws iam get-instance-profile --instance-profile-name "$BOX" >/dev/null 2>&1; then
		do_ aws iam create-instance-profile --instance-profile-name "$BOX" >/dev/null
		do_ aws iam add-role-to-instance-profile --instance-profile-name "$BOX" --role-name "$BOX"
	fi
}

ensure_bucket() {
	if ! aws s3api head-bucket --bucket "$BUCKET" >/dev/null 2>&1; then
		do_ aws s3api create-bucket --bucket "$BUCKET" --create-bucket-configuration "LocationConstraint=$REGION" >/dev/null
	fi
	do_ aws s3api put-public-access-block --bucket "$BUCKET" \
		--public-access-block-configuration BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
	do_ aws s3api put-bucket-encryption --bucket "$BUCKET" \
		--server-side-encryption-configuration '{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"AES256"}}]}'
	do_ aws s3api put-bucket-lifecycle-configuration --bucket "$BUCKET" \
		--lifecycle-configuration '{"Rules":[{"ID":"staging-30d","Status":"Enabled","Filter":{},"Expiration":{"Days":30}}]}'
}

ensure_db() { # db-group subnet...
	local sg=$1; shift
	if ! aws rds describe-db-subnet-groups --db-subnet-group-name "$DB" >/dev/null 2>&1; then
		do_ aws rds create-db-subnet-group --db-subnet-group-name "$DB" --db-subnet-group-description "the test KIFF's database" \
			--subnet-ids "$@" --tags "Key=$TAG_KEY,Value=$NAME" >/dev/null
	fi
	if ! aws rds describe-db-instances --db-instance-identifier "$DB" >/dev/null 2>&1; then
		do_ aws rds create-db-instance --db-instance-identifier "$DB" --engine postgres --engine-version "$DB_ENGINE_VERSION" \
			--db-instance-class "$DB_CLASS" --allocated-storage 20 --storage-type gp3 --storage-encrypted \
			--db-name kiff --master-username kiff_admin --manage-master-user-password \
			--db-subnet-group-name "$DB" --vpc-security-group-ids "$sg" --no-publicly-accessible --no-multi-az \
			--backup-retention-period 1 --no-deletion-protection --tags "Key=$TAG_KEY,Value=$NAME" >/dev/null
		if [ -n "$APPLY" ]; then log "waiting for $DB to be available (several minutes)"; aws rds wait db-instance-available --db-instance-identifier "$DB"; fi
	fi
}

user_data() {
	cat <<USERDATA
#!/bin/bash
set -euo pipefail
dnf -y install jq tar amazon-cloudwatch-agent
cd /tmp
curl -fsSLo caddy.tgz "https://github.com/caddyserver/caddy/releases/download/v${CADDY_VERSION}/caddy_${CADDY_VERSION}_linux_arm64.tar.gz"
echo "${CADDY_SHA512}  caddy.tgz" | sha512sum -c -
tar -xzf caddy.tgz caddy
install -m 0755 -o root -g root caddy /usr/local/bin/caddy
rm -f caddy caddy.tgz
getent group caddy >/dev/null || groupadd --system caddy
getent passwd caddy >/dev/null || useradd --system --gid caddy --home-dir /var/lib/caddy --shell /usr/sbin/nologin caddy
install -d -m 0755 -o caddy -g caddy /var/lib/caddy /var/lib/caddy/logs /etc/caddy
# A placeholder until the first deploy installs the real one: it answers nothing but 503.
printf '{\n\tauto_https off\n}\nhttp:// {\n\trespond 503\n}\n' > /etc/caddy/Caddyfile
chown caddy:caddy /etc/caddy/Caddyfile
cat > /etc/systemd/system/caddy.service <<'UNIT'
[Unit]
Description=Caddy
After=network-online.target
Wants=network-online.target
[Service]
User=caddy
Group=caddy
ExecStart=/usr/local/bin/caddy run --environ --config /etc/caddy/Caddyfile --adapter caddyfile
ExecReload=/usr/local/bin/caddy reload --config /etc/caddy/Caddyfile --adapter caddyfile --force
TimeoutStopSec=5s
LimitNOFILE=1048576
PrivateTmp=true
ProtectSystem=full
AmbientCapabilities=CAP_NET_BIND_SERVICE
[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable --now caddy
USERDATA
}

ensure_box() { # box-group subnet
	local id; id=$(box_id)
	if none "$id"; then
		local ami; ami=$(aws ssm get-parameter --name /aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-arm64 --query Parameter.Value --output text)
		user_data > "$TMP/user-data.sh"
		do_ aws ec2 run-instances --image-id "$ami" --instance-type "$INSTANCE_TYPE" --subnet-id "$2" \
			--security-group-ids "$1" --iam-instance-profile "Name=$BOX" --no-associate-public-ip-address \
			--metadata-options HttpTokens=required,HttpEndpoint=enabled,HttpPutResponseHopLimit=1 \
			--block-device-mappings 'DeviceName=/dev/xvda,Ebs={VolumeSize=20,VolumeType=gp3,Encrypted=true}' \
			--user-data "file://$TMP/user-data.sh" \
			--tag-specifications "ResourceType=instance,Tags=[{Key=Name,Value=$BOX},{Key=$TAG_KEY,Value=$NAME}]" >/dev/null
		if [ -n "$APPLY" ]; then id=$(box_id); log "waiting for $BOX ($id) to run"; aws ec2 wait instance-running --instance-ids "$id"; fi
	fi
	box_id
}

ensure_vpc_origin() { # instance-id
	local id; id=$(vpc_origin_id)
	if none "$id"; then
		local arn="arn:aws:ec2:${REGION}:${ACCOUNT}:instance/$1"
		do_ aws cloudfront create-vpc-origin --vpc-origin-endpoint-config \
			"Name=$BOX,Arn=$arn,HTTPPort=80,HTTPSPort=443,OriginProtocolPolicy=http-only" >/dev/null
		[ -n "$APPLY" ] && log "the VPC origin takes several minutes to deploy; the distributions wait for it"
	fi
	vpc_origin_id
}

# The headers each distribution hands the box: the viewer's own, Host among them, and CloudFront's viewer address.
ensure_request_policy() {
	local id; id=$(aws cloudfront list-origin-request-policies --type custom \
		--query "OriginRequestPolicyList.Items[?OriginRequestPolicy.OriginRequestPolicyConfig.Name=='$NAME'].OriginRequestPolicy.Id | [0]" --output text)
	if none "$id"; then
		do_ aws cloudfront create-origin-request-policy --origin-request-policy-config \
			"{\"Name\":\"$NAME\",\"Comment\":\"the viewer's headers and address, for the test KIFF\",\"HeadersConfig\":{\"HeaderBehavior\":\"allViewerAndWhitelistCloudFront\",\"Headers\":{\"Quantity\":1,\"Items\":[\"CloudFront-Viewer-Address\"]}},\"CookiesConfig\":{\"CookieBehavior\":\"all\"},\"QueryStringsConfig\":{\"QueryStringBehavior\":\"all\"}}" >/dev/null
		id=$(aws cloudfront list-origin-request-policies --type custom \
			--query "OriginRequestPolicyList.Items[?OriginRequestPolicy.OriginRequestPolicyConfig.Name=='$NAME'].OriginRequestPolicy.Id | [0]" --output text)
	fi
	echo "$id"
}

ensure_dist() { # which vpc-origin-id box-private-dns request-policy-id
	local id; id=$(dist_id "$1")
	none "$id" || return 0
	cat > "$TMP/dist-$1.json" <<DIST
{"CallerReference":"$NAME-$1","Comment":"$NAME $1","Enabled":true,"HttpVersion":"http2and3","PriceClass":"PriceClass_100",
 "Origins":{"Quantity":1,"Items":[{"Id":"box","DomainName":"$3","OriginPath":"","CustomHeaders":{"Quantity":0},
  "VpcOriginConfig":{"VpcOriginId":"$2","OriginReadTimeout":60,"OriginKeepaliveTimeout":5}}]},
 "DefaultCacheBehavior":{"TargetOriginId":"box","ViewerProtocolPolicy":"redirect-to-https","Compress":false,
  "AllowedMethods":{"Quantity":7,"Items":["GET","HEAD","OPTIONS","PUT","POST","PATCH","DELETE"],"CachedMethods":{"Quantity":2,"Items":["GET","HEAD"]}},
  "CachePolicyId":"$CACHING_DISABLED","OriginRequestPolicyId":"$4"}}
DIST
	do_ aws cloudfront create-distribution --distribution-config "file://$TMP/dist-$1.json" >/dev/null
}

up() {
	local vpc; vpc=$(vpc_id); none "$vpc" && die "no network named $NET_NAME in this account"
	read -r -a subnets <<<"$(private_subnets "$vpc")"
	[ "${#subnets[@]}" -ge 2 ] || die "the database needs two private subnets in $NET_NAME; found ${#subnets[@]}"
	local box_sg db_sg cf_sg
	box_sg=$(ensure_sg "$vpc" "$BOX" "the test KIFF's box: in from CloudFront's VPC origin alone")
	db_sg=$(ensure_sg "$vpc" "$DB" "the test KIFF's database: in from the box alone")
	refuse_cidr_rules "$box_sg"; refuse_cidr_rules "$db_sg"
	ensure_ingress "$db_sg" 5432 "$box_sg"
	ensure_bucket
	ensure_db "$db_sg" "${subnets[@]}"
	ensure_role
	local box; box=$(ensure_box "$box_sg" "${subnets[0]}")
	local vo; vo=$(ensure_vpc_origin "$box")
	# CloudFront makes its VPC-origin group in the network once the origin exists; the box lets that group in, and nothing else.
	cf_sg=$(sg_id "$vpc" CloudFront-VPCOrigins-Service-SG)
	if none "$cf_sg"; then log "CloudFront's VPC-origin group isn't there yet: run up again once the origin is deployed"; else ensure_ingress "$box_sg" 80 "$cf_sg"; fi
	local rp; rp=$(ensure_request_policy)
	if ! none "$vo" && ! none "$box"; then
		local dns; dns=$(aws ec2 describe-instances --instance-ids "$box" --query 'Reservations[0].Instances[0].PrivateDnsName' --output text)
		local state; state=$(aws cloudfront get-vpc-origin --id "$vo" --query VpcOrigin.Status --output text 2>/dev/null || echo None)
		if [ "$state" = Deployed ]; then
			for w in api mcp app; do ensure_dist "$w" "$vo" "$dns" "$rp"; done
		else
			log "the VPC origin is $state: run up again once it's Deployed, for the three distributions"
		fi
	fi
	[ -n "$APPLY" ] || log "nothing changed: set KIFF_TEST_APPLY=1 to make it"
	status
}

# ─── keys: the test KIFF's own, new, made once ───────────────────
# Each value is made on this machine and goes straight into kiff-test/app;
# nothing is printed. A value already there is kept, so `keys` can run again.
keys() {
	[ -n "$APPLY" ] || { log "would make the test KIFF's own keys into $SECRET (KIFF_TEST_APPLY=1 to make them)"; return; }
	command -v go >/dev/null || die "go is needed to make the gateway's call key"
	local cur="{}"
	if aws secretsmanager describe-secret --secret-id "$SECRET" >/dev/null 2>&1; then
		cur=$(aws secretsmanager get-secret-value --secret-id "$SECRET" --query SecretString --output text)
	fi
	printf '%s' "$cur" > "$TMP/cur.json"; chmod 600 "$TMP/cur.json"
	rand() { od -An -tx1 -N32 /dev/urandom | tr -d ' \n'; }
	b64() { head -c 32 /dev/urandom | base64 | tr -d '\n'; }
	b64url() { head -c 32 /dev/urandom | base64 | tr -d '\n=' | tr '+/' '-_'; }
	# The gateway's call key pair, as production's is made: "kiff-gateway new-call-key" prints both halves.
	(cd "$REPO_ROOT/gateway" && go run ./cmd/gateway new-call-key -id=test1) > "$TMP/callkey" 2>/dev/null \
		|| die "couldn't make the gateway's call key"
	chmod 600 "$TMP/callkey"
	SESSION=$(rand) ANCHOR=$(rand) DEMO=$(rand) SIGNIN=$(rand) GWKEYS="k1:$(b64)" PERMIT="test1:$(b64url)" \
	python3 - "$TMP/cur.json" "$TMP/callkey" "$TMP/new.json" <<'PY'
import json, os, sys
cur = json.load(open(sys.argv[1]))
# new-call-key prints KIFF_GATEWAY_SIGNING_KEY=… and KIFF_GATEWAY_VERIFY_KEYS=… lines.
kv = dict(l.split("=", 1) for l in open(sys.argv[2]).read().split() if "=" in l)
made = {
    "session_secret": os.environ["SESSION"],
    "anchor_private_key": os.environ["ANCHOR"],
    "web_demo_key": os.environ["DEMO"],
    "signin_code_key": os.environ["SIGNIN"],
    # The permit key, kid:base64url(32-byte seed): what a try's yes is signed with.
    "permit_key": os.environ["PERMIT"],
    "gateway_keys": os.environ["GWKEYS"],
    "gateway_call_key": kv.get("KIFF_GATEWAY_SIGNING_KEY", ""),
    "gateway_call_verify": kv.get("KIFF_GATEWAY_VERIFY_KEYS", ""),
}
if not made["gateway_call_key"] or not made["gateway_call_verify"]:
    sys.exit("the gateway's call key wasn't read")
for k, v in made.items():
    cur.setdefault(k, v)
json.dump(cur, open(sys.argv[3], "w"))
print("holds:", sorted(cur))
PY
	chmod 600 "$TMP/new.json"
	if aws secretsmanager describe-secret --secret-id "$SECRET" >/dev/null 2>&1; then
		aws secretsmanager put-secret-value --secret-id "$SECRET" --secret-string "file://$TMP/new.json" >/dev/null
	else
		aws secretsmanager create-secret --name "$SECRET" --secret-string "file://$TMP/new.json" \
			--description "the test KIFF's one secret: its named values, its own and new" --tags "Key=$TAG_KEY,Value=$NAME" >/dev/null
	fi
	log "the test KIFF's keys are in $SECRET (nothing printed)"
}

# ─── deploy: scripts/deploy.sh, pointed at this stack ─────────────
deploy() {
	local box; box=$(box_id); none "$box" && die "no box: run up first"
	local db_host db_secret kiff_secret
	db_host=$(aws rds describe-db-instances --db-instance-identifier "$DB" --query 'DBInstances[0].Endpoint.Address' --output text)
	db_secret=$(aws rds describe-db-instances --db-instance-identifier "$DB" --query 'DBInstances[0].MasterUserSecret.SecretArn' --output text)
	kiff_secret=$(aws secretsmanager describe-secret --secret-id "$SECRET" --query ARN --output text)
	local api mcp app
	api=$(dist_host api); mcp=$(dist_host mcp); app=$(dist_host app)
	for v in api mcp app; do none "${!v}" && die "no CloudFront name for $v yet: run up until it has three"; done
	: "${KIFF_TEST_CLERK_PUBLISHABLE_KEY:?the publishable key of the Clerk development instance (pk_test_…), public}"
	: "${KIFF_TEST_CLERK_FRONTEND_API:?the frontend host of the Clerk development instance}"
	: "${KIFF_TEST_SIGN_INS_URL:?the account page of the Clerk development instance (https://…/user), where a person sees their devices}"
	(
		cd "$REPO_ROOT"
		export KIFF_ENV=teststack AWS_REGION="$REGION" INSTANCE_ID="$box" STAGING_BUCKET="$BUCKET" \
			DB_HOST="$db_host" DB_SECRET_ARN="$db_secret" KIFF_SECRET_ARN="$kiff_secret" \
			KIFF_TEST_API_HOST="$api" KIFF_TEST_MCP_HOST="$mcp" KIFF_TEST_APP_HOST="$app" \
			KIFF_AUTH_PROVIDER=clerk KIFF_CLERK_PUBLISHABLE_KEY="$KIFF_TEST_CLERK_PUBLISHABLE_KEY" \
			KIFF_CLERK_FRONTEND_API="$KIFF_TEST_CLERK_FRONTEND_API" \
			KIFF_TEST_SIGN_INS_URL="$KIFF_TEST_SIGN_INS_URL" \
			KIFF_TEST_TAFS_WEB_ORIGIN="${KIFF_TEST_TAFS_WEB_ORIGIN:-https://tafs-web.invalid}" \
			KIFF_OPS_SUBJECTS=- KIFF_PRUNE_TENANTS=- \
			PLANQUE_EVENT_SECRET_ARN=- PROOF_STATE_TOKENS_ARN=- CLERK_WEBHOOK_SECRET_ARN=- \
			PERMIT_KEY_SECRET=- PERMIT_PUBLISHED_SECRET=- GOOGLE_PLAY_SERVICE_ACCOUNT_SECRET=-
		bash scripts/deploy.sh "$@"
	)
}

# ─── status and down ──────────────────────────────────────────────
status() {
	local box; box=$(box_id)
	echo "box: $(none "$box" && echo none || aws ec2 describe-instances --instance-ids "$box" --query 'Reservations[0].Instances[0].State.Name' --output text)"
	echo "database: $(aws rds describe-db-instances --db-instance-identifier "$DB" --query 'DBInstances[0].DBInstanceStatus' --output text 2>/dev/null || echo none)"
	echo "bucket: $(aws s3api head-bucket --bucket "$BUCKET" >/dev/null 2>&1 && echo yes || echo none)"
	echo "secret: $(aws secretsmanager describe-secret --secret-id "$SECRET" --query Name --output text 2>/dev/null || echo none)"
	local vo; vo=$(vpc_origin_id)
	echo "VPC origin: $(none "$vo" && echo none || aws cloudfront get-vpc-origin --id "$vo" --query VpcOrigin.Status --output text)"
	for w in api mcp app; do echo "$w: $(dist_host "$w")"; done
}

down() {
	[ -n "$APPLY" ] || { log "would take the test KIFF away whole (KIFF_TEST_APPLY=1 to do it)"; status; return; }
	for w in api mcp app; do
		local id; id=$(dist_id "$w"); none "$id" && continue
		local etag; etag=$(aws cloudfront get-distribution-config --id "$id" --query ETag --output text)
		aws cloudfront get-distribution-config --id "$id" --query DistributionConfig > "$TMP/d.json"
		python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));d["Enabled"]=False;json.dump(d,open(sys.argv[1],"w"))' "$TMP/d.json"
		aws cloudfront update-distribution --id "$id" --if-match "$etag" --distribution-config "file://$TMP/d.json" >/dev/null
		aws cloudfront wait distribution-deployed --id "$id"
		etag=$(aws cloudfront get-distribution --id "$id" --query ETag --output text)
		aws cloudfront delete-distribution --id "$id" --if-match "$etag"
	done
	local vo; vo=$(vpc_origin_id)
	if ! none "$vo"; then aws cloudfront delete-vpc-origin --id "$vo" --if-match "$(aws cloudfront get-vpc-origin --id "$vo" --query ETag --output text)" >/dev/null; fi
	local box; box=$(box_id)
	none "$box" || { aws ec2 terminate-instances --instance-ids "$box" >/dev/null; aws ec2 wait instance-terminated --instance-ids "$box"; }
	if aws rds describe-db-instances --db-instance-identifier "$DB" >/dev/null 2>&1; then
		aws rds delete-db-instance --db-instance-identifier "$DB" --skip-final-snapshot --delete-automated-backups >/dev/null
		aws rds wait db-instance-deleted --db-instance-identifier "$DB"
	fi
	aws rds delete-db-subnet-group --db-subnet-group-name "$DB" 2>/dev/null || true
	aws iam remove-role-from-instance-profile --instance-profile-name "$BOX" --role-name "$BOX" 2>/dev/null || true
	aws iam delete-instance-profile --instance-profile-name "$BOX" 2>/dev/null || true
	aws iam delete-role-policy --role-name "$BOX" --policy-name "$BOX" 2>/dev/null || true
	aws iam detach-role-policy --role-name "$BOX" --policy-arn arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore 2>/dev/null || true
	aws iam delete-role --role-name "$BOX" 2>/dev/null || true
	local vpc; vpc=$(vpc_id)
	for g in "$DB" "$BOX"; do local id; id=$(sg_id "$vpc" "$g"); none "$id" || aws ec2 delete-security-group --group-id "$id" 2>/dev/null || true; done
	aws s3 rm "s3://$BUCKET" --recursive --only-show-errors 2>/dev/null || true
	aws s3api delete-bucket --bucket "$BUCKET" 2>/dev/null || true
	aws secretsmanager delete-secret --secret-id "$SECRET" --recovery-window-in-days 7 >/dev/null 2>&1 || true
	log "the test KIFF is taken away; its secret can be restored for 7 days"
	status
}

cmd=${1:-plan}; shift || true
case "$cmd" in
plan) APPLY=""; up ;;
up) up ;;
keys) keys ;;
deploy) deploy "$@" ;;
status) status ;;
down) down ;;
*) die "usage: $0 plan|up|keys|deploy|status|down" ;;
esac
