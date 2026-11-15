#!/usr/bin/env python3
"""Check the committed preference inventory against pinned Rectangle.

Usage: python3 scripts/check_preference_inventory.py /path/to/Rectangle/Config/Defaults.swift
Run from the repository root. The source file must be from Rectangle commit
875182d2690e4b8fdf485467b31a3233d630581f.

Every `static let <name> = <Type>Default(...)` declaration in Defaults.swift is a
preference. Declarations with an explicit `key: "..."` use that string. Declarations
without one use the key hard-coded by their type; those types are listed in
DERIVED_KEYS and must be verified against the upstream type when the pin changes.
"""

import csv
import re
import sys
from pathlib import Path

ALLOWED_STATUSES = {"supported", "partial", "planned", "unsupported"}
NEEDS_NOTES = {"partial", "unsupported"}
ISSUE_LINK = re.compile(r"\[#\d+\]\(https://github\.com/amammay/gowindowmanager/issues/\d+\)")
DECLARATION = re.compile(r"^[ \t]*static let (\w+) = (\w*Default)\b(?:<.*?>)?\(", re.M)
STATIC_MEMBER = re.compile(r"^[ \t]*static ", re.M)
KEY_LITERAL = re.compile(r'key:\s*"([^"]+)"')
KEY_OCCURRENCES = re.compile(r'key:\s*"')
# Types whose declarations omit key: and hard-code the key in their class body
# (SubsequentExecutionMode.swift and WindowCalculation/CycleSize.swift at 875182d).
DERIVED_KEYS = {
    "SubsequentExecutionDefault": "subsequentExecutionMode",
    "CycleSizesDefault": "selectedCycleSizes",
}


def parse_upstream(source: str):
    """Return (name, type, key) for each preference declaration, in source order."""
    matches = list(DECLARATION.finditer(source))
    declarations = []
    for match in matches:
        name, type_name = match.group(1), match.group(2)
        following = STATIC_MEMBER.search(source, match.end())
        end = following.start() if following else len(source)
        segment = source[match.end():end]
        literal = KEY_LITERAL.search(segment)
        if literal:
            key = literal.group(1)
        elif type_name in DERIVED_KEYS:
            key = DERIVED_KEYS[type_name]
        else:
            raise ValueError(f"declaration {name} ({type_name}) has no key and no derived key")
        declarations.append((name, type_name, key))
    return declarations


def main() -> int:
    if len(sys.argv) != 2:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    source = Path(sys.argv[1]).read_text()
    try:
        declarations = parse_upstream(source)
    except ValueError as error:
        print(f"parser error: {error}", file=sys.stderr)
        return 2

    # Parser sanity: a regex miss must fail loudly rather than shrink the inventory.
    literal_keys = KEY_LITERAL.findall(source)
    if len(literal_keys) != len(KEY_OCCURRENCES.findall(source)):
        print('parser error: key literal regex missed a key: "..." occurrence', file=sys.stderr)
        return 2
    derived = sum(1 for _, type_name, _ in declarations if type_name in DERIVED_KEYS)
    if len(declarations) != len(literal_keys) + derived:
        print(
            f"parser error: parsed {len(declarations)} declarations, expected "
            f"{len(literal_keys)} key literals plus {derived} derived-key declarations",
            file=sys.stderr,
        )
        return 2

    upstream_keys = [key for _, _, key in declarations]
    upstream = set(upstream_keys)

    with Path("docs/preference-inventory.tsv").open(newline="") as handle:
        reader = csv.DictReader(handle, delimiter="\t")
        if reader.fieldnames != ["key", "type", "upstream_default", "status", "notes"]:
            print(f"unexpected header: {reader.fieldnames}", file=sys.stderr)
            return 1
        rows = list(reader)

    errors = []
    mapped = [row["key"] for row in rows]
    duplicates = sorted({key for key in mapped if mapped.count(key) > 1})
    if duplicates:
        errors.append(f"inventory contains duplicate keys: {duplicates}")
    if len(upstream_keys) != len(upstream):
        errors.append(f"upstream declares duplicate keys: {sorted({k for k in upstream_keys if upstream_keys.count(k) > 1})}")
    if set(mapped) != upstream:
        errors.append(
            f"inventory mismatch: missing={sorted(upstream - set(mapped))}; extra={sorted(set(mapped) - upstream)}"
        )
    for row in rows:
        key, status, notes = row["key"], row["status"], row["notes"].strip()
        if status not in ALLOWED_STATUSES:
            errors.append(f"{key}: invalid status {status!r}")
        if status == "planned" and not ISSUE_LINK.search(notes):
            errors.append(f"{key}: planned row lacks an issue link")
        if status in NEEDS_NOTES and not notes:
            errors.append(f"{key}: {status} row has empty notes")
        if None in row or any(value is None for value in row.values()):
            errors.append(f"{key}: row has the wrong number of columns")

    if errors:
        print("\n".join(errors), file=sys.stderr)
        return 1

    counts = {status: sum(1 for row in rows if row["status"] == status) for status in sorted(ALLOWED_STATUSES)}
    print(
        f"OK: {len(upstream)} upstream preferences inventoried "
        f"({counts['supported']} supported, {counts['partial']} partial, "
        f"{counts['planned']} planned, {counts['unsupported']} unsupported)."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
