#!/usr/bin/env python3
"""Check the committed action map against pinned Rectangle and this CLI.

Usage: python3 scripts/check_action_parity.py /path/to/Rectangle/WindowAction/WindowAction.swift
Run from the repository root. The source file must be from Rectangle commit
875182d2690e4b8fdf485467b31a3233d630581f.
"""

import csv
import re
import subprocess
import sys
from pathlib import Path


def kebab(name: str) -> str:
    return re.sub(r"(?<!^)(?=[A-Z])", "-", name).lower()


def main() -> int:
    if len(sys.argv) != 2:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    source = Path(sys.argv[1]).read_text()
    try:
        active = source.split("static let active = [", 1)[1].split("\n    ]", 1)[0]
    except IndexError:
        print("could not find WindowAction.active", file=sys.stderr)
        return 2
    upstream = [kebab(name) for name in re.findall(r"\b([A-Za-z][A-Za-z0-9]*)\b", active)]

    with Path("docs/action-parity.tsv").open(newline="") as handle:
        rows = list(csv.DictReader(handle, delimiter="\t"))
    mapped = [row["action"] for row in rows]
    errors = []
    if len(upstream) != 143:
        errors.append(f"expected 143 upstream active actions, found {len(upstream)}")
    if len(mapped) != len(set(mapped)):
        errors.append("mapping contains duplicate action names")
    if set(mapped) != set(upstream):
        errors.append(f"mapping mismatch: missing={sorted(set(upstream)-set(mapped))}; extra={sorted(set(mapped)-set(upstream))}")
    if any(row["status"] not in {"implemented", "partial", "pending"} for row in rows):
        errors.append("mapping has an invalid status")

    output = subprocess.check_output(["go", "run", ".", "actions"], text=True)
    cli_rows = [line.split()[0] for line in output.splitlines() if line.strip()]
    cli = set(cli_rows)
    if len(cli_rows) != len(cli):
        errors.append("CLI catalogue contains duplicate action names")
    declared = {row["action"] for row in rows if row["status"] != "pending"}
    if cli != declared:
        errors.append(f"CLI/mapping mismatch: CLI-only={sorted(cli-declared)}; map-only={sorted(declared-cli)}")

    if errors:
        print("\n".join(errors), file=sys.stderr)
        return 1
    print(f"OK: {len(upstream)} upstream actions mapped; {len(cli)} CLI names ({len(cli)-1} one-shot plus session-only restore).")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
