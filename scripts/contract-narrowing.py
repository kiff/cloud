#!/usr/bin/env python3
"""The connection contract's narrowing check (contract/testdata).

A case KIFF accepted on the base that this change refuses, or removes, is a narrowing: a connector on an older pin still
sends it, and would be refused in production. It fails the check unless the pull request's body names each such case on a
line "Contract narrows: <id>, <id>…". Such a change then ships only past the deploy's pinned-vector check (two shapes for
one release). Every vector file counts: registrations.json, cards.json and checkouts.json (a checkout that opened and is
now refused), and a relay update after a case ("<id>:update").

    scripts/contract-narrowing.py <base-ref>      # PR_BODY in the environment
"""
import json
import os
import re
import subprocess
import sys

FILES = ["contract/testdata/registrations.json", "contract/testdata/cards.json", "contract/testdata/checkouts.json"]


def accepted(doc):
    """Each case's id and whether KIFF accepts it; a relay update after a case is its own entry, "<id>:update"."""
    out = {}
    for c in doc.get("cases", []):
        want = c.get("want", {})
        # A registration or a Card is accepted by its status; a checkout by opening its purchase.
        out[c["id"]] = want.get("status") in (200, 201, 204) or want.get("outcome") == "opened"
        if c.get("update"):
            out[c["id"] + ":update"] = c["update"].get("want", {}).get("status") in (200, 201, 204)
    return out


def cases(ref, path):
    try:
        raw = subprocess.run(["git", "show", f"{ref}:{path}"], capture_output=True, check=True).stdout
    except subprocess.CalledProcessError:
        return {}
    return accepted(json.loads(raw))


def narrowed(base, head):
    out = []
    for path in FILES:
        before = cases(base, path)
        try:
            with open(path) as f:
                after = accepted(json.load(f))
        except FileNotFoundError:
            after = {}
        for cid, ok in sorted(before.items()):
            if ok and not after.get(cid):
                out.append(cid)
    return out


def named(body):
    ids = set()
    for line in body.splitlines():
        m = re.match(r"\s*Contract narrows:\s*(.+)$", line)
        if m:
            ids.update(x.strip().strip("`") for x in m.group(1).split(",") if x.strip())
    return ids


def main():
    base = sys.argv[1] if len(sys.argv) > 1 else "origin/main"
    out = narrowed(base, "HEAD")
    if not out:
        print("contract: nothing KIFF accepted is refused now")
        return 0
    missing = [c for c in out if c not in named(os.environ.get("PR_BODY", ""))]
    if missing:
        print("contract: this change refuses or removes cases KIFF accepted, and the pull request doesn't say so:")
        for c in missing:
            print(f"  {c}")
        print('Name each on a line "Contract narrows: <id>, …" in the pull request\'s body, and ship it as two shapes for one release.')
        return 1
    print("contract: narrows " + ", ".join(out) + ", as the pull request says")
    return 0


if __name__ == "__main__":
    sys.exit(main())
