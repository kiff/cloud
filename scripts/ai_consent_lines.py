#!/usr/bin/env python3
"""Pin the tafs app's AI consent lines for the Privacy pages' drift test.

Each /<lang>/privacy page quotes the tafs app's consent "in these words", in
its "ai-in-tafs" list: lines 1 and 2 joined, then lines 3 to 7. The app's
lines are the text people agree to, so the page follows the app, never the
other way round.

Usage:
  python3 scripts/ai_consent_lines.py <tafs>/runtime/src/cloud/words <tafs commit> \
    > web/internal/pages/testdata/ai_consent_lines.json

Run it again whenever tafs changes ai_consent_lines, and correct the pages the
test then names.
"""
import json
import pathlib
import re
import sys

words, commit = pathlib.Path(sys.argv[1]), sys.argv[2]
lines = {}
for f in sorted(words.glob("*.ts")):
    m = re.search(r"\bai_consent_lines:\s*(\[.*?\]),\n", f.read_text(encoding="utf-8"), re.S)
    if m:
        lines[f.stem] = json.loads(m.group(1))
for lang, ls in lines.items():
    if len(ls) != 7:
        sys.exit(f"{lang}: {len(ls)} consent lines, not 7")
json.dump({"from": f"kiff/tafs {commit} runtime/src/cloud/words", "lines": lines},
          sys.stdout, ensure_ascii=False, indent=1, sort_keys=True)
print()
