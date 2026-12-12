"""Tests for scripts/public_text.py, run by scripts/check.sh: python3 -m unittest discover -s scripts -p 'test_*.py'.

The names are built here from their parts, so this file never spells one out."""
import hashlib
import os
import re
import subprocess
import sys
import time
import unittest

SCRIPT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "public_text.py")
LANES = [("mac", "local"), ("desktop", "macos"), ("desktop", "pc"), ("dev", "android"), ("qa", "kiff"), ("qa", "review"),
         ("parity", "steward"), ("legal", "i18n"), ("knowledge", "graph"), ("integrations", "prover")]


def caught(text):
    """True when the check refuses this text as a pull request's."""
    run = subprocess.run([sys.executable, SCRIPT, "--text"], input=text, capture_output=True, text=True, timeout=60)
    if run.returncode not in (0, 1):
        raise AssertionError(run.stderr)
    return run.returncode == 1


class PublicText(unittest.TestCase):
    def test_every_lane_is_found(self):
        for a, b in LANES:
            lane = f"{a}-{b}"
            self.assertTrue(caught(f"from {lane}\n"), lane)
            self.assertTrue(caught(f"From {lane.upper()}\n"), lane)
        self.assertTrue(caught("as {} said\n".format("-".join(["tafs", "cloud"]))))

    def test_a_name_inside_a_longer_hyphenated_word_is_found(self):
        lane = "-".join(["desktop", "pc"])
        for compound in [f"{lane}-like", f"pre-{lane}", f"a-{lane}-b"]:
            self.assertTrue(caught(f"a {compound} layout\n"), compound)

    def test_plain_words_and_a_shared_part_are_left(self):
        lane = "-".join(["qa", "kiff"])
        for line in ["the desktop PC app", "a desktop-app layout", "a pc-like screen", "tafs cloud answers",
                     f"an {lane}s note", "a qa note"]:
            self.assertFalse(caught(line + "\n"), line)

    def test_a_word_of_many_parts_is_read_quickly_and_a_name_deep_in_it_is_found(self):
        # Anyone can write a review on a public pull request: its words must never hold the check past its time.
        lane = "-".join(["qa", "kiff"])
        long_word = "-".join(["a"] * 20000)
        started = time.monotonic()
        self.assertFalse(caught(f"{long_word} note\n"))
        self.assertTrue(caught(f"{long_word}-{lane}-{long_word}\n"))
        self.assertLess(time.monotonic() - started, 5)

    def test_the_list_is_the_shared_one(self):
        source = open(SCRIPT, encoding="utf-8").read()
        listed = set()
        for var in ("NAMES", "LOGINS"):
            listed |= set(re.search(var + r' = set\("""(.*?)"""', source, re.S).group(1).split())
        # The service's name is on this repository's list too; the shared list leaves it out, since another repository's
        # code names the function by it.
        listed.discard(hashlib.sha256("-".join(["tafs", "cloud"]).encode()).hexdigest()[:16])
        self.assertEqual(len(listed), 29)
        digest = hashlib.sha256("".join(h + "\n" for h in sorted(listed)).encode()).hexdigest()
        self.assertTrue(digest.startswith("9d1998ed546a9365"), digest)
        self.assertGreaterEqual(int(re.search(r"^RUN_PARTS = (\d+)$", source, re.M).group(1)), 2)


if __name__ == "__main__":
    unittest.main()
