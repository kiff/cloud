#!/usr/bin/env python3
"""What a look's answer can hand over, read from its vendor's own API description.

For each tool in looks.tsv it prints the fields of the answer that can hold an address or a secret, less those KIFF's row
names already (link_in: left out; links_kept: a page that needs a sign-in). Whoever puts a look on an app's list
(only_looks) reads this first. It's a help for a reader: which fields it prints rests on their names, types and what the
vendor says of them, and nothing in KIFF decides by it.

    python3 scripts/look_fields/look_fields.py [TOOL or APP ...]     (needs PyYAML and the network; no key)

looks.tsv: tool, where the vendor publishes its description, METHOD, path (for a Google discovery document, the method's
own name: spreadsheets.values.get). A vendor that publishes none: tool, the page two people read, "page".
"""
import functools, glob, json, os, re, sys, urllib.request

import yaml

HERE = os.path.dirname(os.path.abspath(__file__))
CLASSES = os.path.join(HERE, "../../gateway/internal/gateway/classes")
ADDRESS = re.compile(r"ur[il]s?$|link|href|uri|address|location$", re.I)
SECRET = re.compile(r"token|secret|passw|passcode|pin$|api_?key|credential|signature|private", re.I)
SAYS_ADDRESS = re.compile(r"\bURL\b|\bURI\b|\blink\b")
DEEPEST = 7


class Loader(getattr(yaml, "CSafeLoader", yaml.SafeLoader)):
    """YAML as the vendors write it: "=" on its own is a word."""


Loader.add_constructor("tag:yaml.org,2002:value", lambda loader, node: node.value)


@functools.cache
def fetch(url):
    # A few vendors' sites answer no program that names none.
    with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"}), timeout=120) as r:
        raw = r.read().decode("utf-8")
    if raw.lstrip()[:1] == "{":
        return json.loads(raw)
    return yaml.load(raw, Loader)


def pointed(doc, ref):
    """(document, what ref points to): in doc, by a discovery schema's name, or in another file of the vendor's."""
    if ref.startswith("http"):
        url, _, inside = ref.partition("#")
        return pointed(fetch(url), "#" + inside) if inside else (fetch(url), fetch(url))
    if not ref.startswith("#/"):
        return doc, doc.get("schemas", {}).get(ref, {})
    at = doc
    for part in ref[2:].split("/"):
        at = at[part.replace("~1", "/").replace("~0", "~")]
    return doc, at


def answer(doc, method, path):
    """(document, the schema of what the call answers when it goes well)."""
    if "discoveryVersion" in doc:
        *resources, name = path.split(".")
        at = doc
        for part in resources:
            at = at["resources"][part]
        return doc, at["methods"][name].get("response") or {}
    op = doc["paths"][path]
    if "$ref" in op:
        doc, op = pointed(doc, op["$ref"])
    responses = op[method.lower()]["responses"]
    good = next((responses[c] for c in ("200", 200, "201", 201, "default", "2XX") if c in responses), {})
    if "$ref" in good:
        doc, good = pointed(doc, good["$ref"])
    if content := good.get("content"):
        return doc, (content.get("application/json") or next(iter(content.values()))).get("schema") or {}
    return doc, good.get("schema") or {}


def walk(doc, schema, path, inside, seen, found):
    """Adds to found each field under schema that can hold an address or a secret, by its way down, with the vendor's words."""
    if not isinstance(schema, dict):
        return
    if ref := schema.get("$ref"):
        here = (ref, path[-1] if path else "")
        if ref in inside or here in seen:
            return
        if len(path) > DEEPEST:
            found.setdefault((*path, "{not looked further down}"), ref)
            return
        seen.add(here)
        try:
            doc, at = pointed(doc, ref)
        except KeyError:
            found.setdefault((*path, "{not in the vendor's description}"), ref)
            return
        return walk(doc, at, path, inside | {ref}, seen, found)
    down = lambda s, way: walk(doc, s, way, inside, seen, found)
    for key in ("allOf", "anyOf", "oneOf"):
        ways = schema.get(key) or []
        # An object answered as its id unless it's asked for (an "expand") isn't in the plain answer.
        if key == "anyOf" and any(w.get("type") == "string" for w in ways):
            continue
        for w in ways:
            down(w, path)
    down(schema.get("items"), path)
    down(schema.get("additionalProperties"), path + ["*"])
    for name, field in (schema.get("properties") or {}).items():
        if not isinstance(field, dict) or field.get("x-ms-navigationProperty"):
            continue
        way, kind = path + [name], field.get("type")
        says = " ".join(str(field.get("description") or "").split())
        mixed = field.get("anyOf") or field.get("oneOf")
        plain = kind not in ("array", "object") and not (field.get("properties") or field.get("$ref") or field.get("allOf") or mixed)
        if (plain or kind == "array" or mixed) and kind not in ("boolean", "integer", "number") and (
                field.get("format") in ("uri", "url") or ADDRESS.search(name) or SECRET.search(name)
                or "http" in str(field.get("example") or "") or SAYS_ADDRESS.search(says)):
            found.setdefault(tuple(way), says[:150])
        if kind == "object" and not any(field.get(k) for k in ("properties", "allOf", "anyOf", "oneOf", "additionalProperties")):
            found.setdefault((*way, "{anything}"), says[:150])
        down(field, way)


def named(places, way):
    """Whether one of a row's places (link_in, links_kept) holds the field at way: the last name of the place is on the
    way, with the names before it above it, in order. A place holds everything inside it."""
    low = lambda s: re.sub(r"[^a-z0-9]", "", s.lower())
    way = [low(w) for w in way]
    for place in places or []:
        *above, last = [low(p) for p in ([place] if place.startswith("@") else place.split("."))]
        for i, name in enumerate(way):
            if name != last:
                continue
            at = 0
            for w in way[:i]:
                if at < len(above) and w == above[at]:
                    at += 1
            if at == len(above):
                return True
    return False


def main(asked):
    rows, apps = {}, {}
    for f in glob.glob(CLASSES + "/*.json"):
        with open(f, encoding="utf-8") as file:
            table = json.load(file)
        rows.update({r["name"]: r for r in table.get("tools", [])})
        apps.update({t: table["app"] for t in (table.get("only_looks") or {}).get("tools", [])})
    unread = 0
    with open(os.path.join(HERE, "looks.tsv"), encoding="utf-8") as looks:
        for line in looks:
            tool, source, *call = line.rstrip("\n").split("\t")
            if line.startswith("#") or asked and tool not in asked and apps.get(tool) not in asked:
                continue
            if call == ["page"]:
                print(f"\n## {tool}: no description published; read on {source}")
                continue
            found = {}
            try:
                doc, schema = answer(fetch(source), *call)
                walk(doc, schema, [], frozenset(), set(), found)
            except Exception as e:  # one vendor's file must not hide the others'
                print(f"\n!! {tool}: NOT READ, {type(e).__name__}: {e}")
                unread += 1
                continue
            row = rows.get(tool, {})
            gone = [w for w in found if named(row.get("link_in"), w)]
            kept = [w for w in found if w not in gone and named(row.get("links_kept"), w)]
            left = {w: s for w, s in sorted(found.items()) if w not in gone and w not in kept}
            print(f"\n## {tool}: {len(found)} fields, {len(gone)} left out, {len(kept)} kept, {len(left)} named by nobody")
            for w, says in left.items():
                print("  ", ".".join(w), "|", says)
            if nowhere := [p for p in row.get("link_in") or [] if not any(named([p], w) for w in found)]:
                print("   the row names what the answer doesn't have:", ", ".join(nowhere))
    return 1 if unread else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
