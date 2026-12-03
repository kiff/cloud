"""status.py against stubbed AWS and GitHub: what it posts for each kind of build.

    python3 -I deploy/kiff-verify/status_test.py

Builds expect.json from aws.sh's own buildspecs, as aws.sh does, so a change
to the buildspec is tested as it ships. Needs bash and python3 only.
"""
import copy
import hashlib
import importlib
import json
import os
import subprocess
import sys
import tempfile
import types
import unittest
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
IMAGE = "aws/codebuild/amazonlinux-x86_64-standard:5.0"
ROLE = "the-build-role"


def spec(pg):
    script = f'source <(sed -n "/^buildspec() {{/,/^}}/p" "{HERE}/aws.sh"); buildspec "{pg}"'
    return subprocess.run(["bash", "-c", script], capture_output=True, text=True, check=True).stdout


class ClientError(Exception):
    def __init__(self, code):
        super().__init__(code)
        self.response = {"Error": {"Code": code}}


class Status(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.spec, cls.spec_pg = spec(""), spec("1")
        cls.dir = tempfile.mkdtemp()
        sha = lambda s: hashlib.sha256(s.encode()).hexdigest()
        expect = {"image": IMAGE, "compute": "BUILD_GENERAL1_MEDIUM", "service_role": ROLE,
                  "projects": {"kiff-verify": {"buildspec_sha256": sha(cls.spec), "privileged": False},
                               "kiff-verify-pg": {"buildspec_sha256": sha(cls.spec_pg), "privileged": True}}}
        with open(os.path.join(cls.dir, "expect.json"), "w") as f:
            json.dump(expect, f)
        with open(os.path.join(HERE, "status.py")) as src, open(os.path.join(cls.dir, "status.py"), "w") as dst:
            dst.write(src.read())

        exceptions = types.ModuleType("botocore.exceptions")
        exceptions.ClientError = ClientError
        sys.modules["botocore"] = types.ModuleType("botocore")
        sys.modules["botocore.exceptions"] = exceptions
        cls.state = {"build": None, "token": "tok"}
        state = cls.state

        class CodeBuild:
            def batch_get_builds(self, ids):
                state["ids"] = ids
                return {"builds": [state["build"]]}

        class Secrets:
            def get_secret_value(self, SecretId):
                if state["token"] is None:
                    raise ClientError("ResourceNotFoundException")
                return {"SecretString": state["token"]}

        boto3 = types.ModuleType("boto3")
        boto3.client = lambda name: CodeBuild() if name == "codebuild" else Secrets()
        sys.modules["boto3"] = boto3
        cls.posts = []

        class Reply:
            status = 201
            def __enter__(self): return self
            def __exit__(self, *a): pass

        urllib.request.urlopen = lambda req, timeout: cls.posts.append((req.full_url, json.loads(req.data))) or Reply()
        os.environ.update(AWS_REGION="eu-west-1", TOKEN_SECRET="kiff-verify/github-status")
        sys.path.insert(0, cls.dir)
        cls.status = importlib.import_module("status")

    def good(self, project="kiff-verify"):
        pg = project == "kiff-verify-pg"
        return {"projectName": project, "buildStatus": "SUCCEEDED", "serviceRole": ROLE,
                "source": {"type": "NO_SOURCE", "buildspec": self.spec_pg if pg else self.spec},
                "cache": {"type": "NO_CACHE"}, "debugSession": {"sessionEnabled": False},
                "environment": {"type": "LINUX_CONTAINER", "image": IMAGE, "computeType": "BUILD_GENERAL1_MEDIUM",
                                "privilegedMode": pg,
                                "environmentVariables": [{"name": "REPO", "value": "cloud" if pg else "tafs", "type": "PLAINTEXT"},
                                                         {"name": "SHA", "value": "b" * 40, "type": "PLAINTEXT"}]}}

    def post(self, build, token="tok"):
        self.state.update(build=build, token=token)
        n = len(self.posts)
        out = self.status.handler({"detail": {"project-name": build["projectName"],
                                              "build-id": f"build-arn:build/{build['projectName']}:id-1"}}, None)
        return self.posts[-1][1] if len(self.posts) > n else out

    def changed(self, change, project="kiff-verify"):
        b = self.good(project)
        change(b)
        return self.post(b)

    def test_as_defined(self):
        p = self.post(self.good())
        self.assertEqual(p["state"], "success")
        self.assertEqual(self.state["ids"], ["kiff-verify:id-1"])
        self.assertEqual(self.posts[-1][0], "https://api.github.com/repos/kiff/tafs/statuses/" + "b" * 40)
        self.assertEqual(self.changed(lambda b: b.update(buildStatus="FAILED"))["state"], "failure")
        self.assertEqual(self.post(self.good("kiff-verify-pg"))["state"], "success")

    def test_overrides_prove_nothing(self):
        cases = {
            "buildspec": lambda b: b["source"].update(buildspec="version: 0.2\nphases:\n  build:\n    commands:\n      - true\n"),
            "privileged": lambda b: b["environment"].update(privilegedMode=True),
            "image": lambda b: b["environment"].update(image="other:latest"),
            "compute": lambda b: b["environment"].update(computeType="BUILD_GENERAL1_LARGE"),
            "role": lambda b: b.update(serviceRole="another-role"),
            "extra variable": lambda b: b["environment"]["environmentVariables"].append({"name": "GOFLAGS", "value": "-run=X", "type": "PLAINTEXT"}),
            "variable type": lambda b: b["environment"]["environmentVariables"][1].update(type="PARAMETER_STORE"),
            "secondary source": lambda b: b.update(secondarySources=[{"type": "S3"}]),
            "debug session": lambda b: b.update(debugSession={"sessionEnabled": True}),
            "file system": lambda b: b.update(fileSystemLocations=[{"type": "EFS"}]),
            "S3 cache": lambda b: b.update(cache={"type": "S3", "location": "x"}),
            "local cache": lambda b: b.update(cache={"type": "LOCAL", "modes": ["LOCAL_DOCKER_LAYER_CACHE"]}),
            "certificate": lambda b: b["environment"].update(certificate="bucket/ca.pem"),
        }
        for name, change in cases.items():
            with self.subTest(name):
                p = self.changed(change)
                self.assertEqual(p["state"], "error")
                self.assertIn("not run as defined", p["description"])

    def test_not_ours(self):
        self.assertIn("skipped", self.changed(lambda b: b["environment"]["environmentVariables"][0].update(value="other")))
        self.assertIn("skipped", self.changed(lambda b: b["environment"]["environmentVariables"][1].update(value="abc")))
        self.assertIn("skipped", self.status.handler({"detail": {"project-name": "other"}}, None))

    def test_empty_token_posts_nothing(self):
        n = len(self.posts)
        self.assertIn("skipped", self.post(self.good(), token=None))
        self.assertIn("skipped", self.post(self.good(), token=""))
        self.assertEqual(len(self.posts), n)


if __name__ == "__main__":
    unittest.main(verbosity=2)
