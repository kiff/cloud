"""kiff-verify's status poster: one GitHub commit status per finished build.

EventBridge calls it when a kiff-verify build ends. It trusts only what the
build was started with, read back from CodeBuild (BatchGetBuilds), never
anything the build wrote: the build runs a pull request's own code. It posts
`kiff-verify` = success only for SUCCEEDED, with a link to the build's log,
and only when the build ran as the project defines it (expect.json, written
by aws.sh): a start may override the buildspec, image, compute, privileged
mode, role or environment, and such a build proves nothing.
"""
import hashlib
import json
import os
import re
import urllib.request

import boto3
from botocore.exceptions import ClientError

REPOS = {"cloud", "agents", "planque", "tafs", "chutchut"}
PROJECTS = {"kiff-verify", "kiff-verify-pg"}
SHA = re.compile(r"^[0-9a-f]{40}$")
EXPECT = json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "expect.json")))


def as_defined(build):
    """Why the build didn't run as its project defines it, or "" if it did."""
    want = EXPECT["projects"].get(build["projectName"])
    env, src = build.get("environment") or {}, build.get("source") or {}
    spec = hashlib.sha256((src.get("buildspec") or "").encode()).hexdigest()
    checks = [
        (want is not None, "an unknown project"),
        (src.get("type") == "NO_SOURCE" and not build.get("secondarySources"), "another source"),
        # A debug session is a shell inside the running build: ci/verify.sh could be swapped after the checks.
        (not (build.get("debugSession") or {}).get("sessionEnabled"), "a debug session"),
        (not build.get("fileSystemLocations"), "a mounted file system"),
        ((build.get("cache") or {}).get("type", "NO_CACHE") == "NO_CACHE", "a cache"),
        (not env.get("certificate"), "a custom certificate"),
        (want and spec == want["buildspec_sha256"], "another buildspec"),
        (env.get("type") == "LINUX_CONTAINER" and env.get("image") == EXPECT["image"], "another image"),
        (env.get("computeType") == EXPECT["compute"], "another compute type"),
        (want and bool(env.get("privilegedMode")) == want["privileged"], "another privileged mode"),
        (build.get("serviceRole") == EXPECT["service_role"], "another role"),
        (sorted((v["name"], v.get("type", "PLAINTEXT")) for v in env.get("environmentVariables") or [])
         == [("REPO", "PLAINTEXT"), ("SHA", "PLAINTEXT")], "other environment variables"),
    ]
    return next((why for ok, why in checks if not ok), "")


def handler(event, _context):
    detail = event.get("detail") or {}
    if detail.get("project-name") not in PROJECTS:
        return {"skipped": "not a kiff-verify project"}
    build_id = detail.get("build-id", "").split(":build/", 1)[-1]  # the event names the build by its ARN
    region = os.environ["AWS_REGION"]
    build = boto3.client("codebuild").batch_get_builds(ids=[build_id])["builds"][0]
    if build["projectName"] not in PROJECTS:
        return {"skipped": "not a kiff-verify project"}
    started = {v["name"]: v["value"] for v in build["environment"].get("environmentVariables", [])}
    repo, sha = started.get("REPO", ""), started.get("SHA", "")
    if repo not in REPOS or not SHA.match(sha):
        return {"skipped": "not a repository and commit kiff-verify checks"}
    off = as_defined(build)
    if off:
        state, note = "error", f"not run as defined ({off}): proves nothing"
    else:
        state = "success" if build["buildStatus"] == "SUCCEEDED" else "failure"
        note = f"ci/verify.sh at this commit: {build['buildStatus'].lower()}"
    try:
        token = boto3.client("secretsmanager").get_secret_value(SecretId=os.environ["TOKEN_SECRET"]).get("SecretString", "")
    except ClientError as err:  # made empty: no value until a person puts the token in
        if err.response["Error"]["Code"] != "ResourceNotFoundException":
            raise
        token = ""
    if not token.strip():
        return {"skipped": "the token secret is empty"}
    url = (f"https://{region}.console.aws.amazon.com/codesuite/codebuild/projects/{build['projectName']}"
           f"/build/{build_id.replace(':', '%3A')}/log?region={region}")
    body = json.dumps({"state": state, "context": "kiff-verify", "target_url": url,
                       "description": note}).encode()
    req = urllib.request.Request(f"https://api.github.com/repos/kiff/{repo}/statuses/{sha}", data=body, method="POST",
                                 headers={"Authorization": "Bearer " + token.strip(),
                                          "Accept": "application/vnd.github+json", "User-Agent": "kiff-verify"})
    with urllib.request.urlopen(req, timeout=15) as resp:
        return {"posted": state, "repo": repo, "sha": sha[:12], "status": resp.status}
