#!/usr/bin/env python3
"""Report what a change does to the repository's Projections, as a pull request comment.

Usage: projections_report.py BASE HEAD OUT

Compares every projection between two commits and writes into the new directory OUT:

  comment.md            the comment, its images linked as {{images}}/NAME
  <id>.light.png, .dark.png   the picture of each projection that changed
  <id>.html             the same picture, interactive, in one file

Both commits are read with HEAD's projection code, so a change to an extractor
is not mistaken for a change to the program. PROJECTIONS_CLI names the
executable (default: projections). This runs the extractors in
.github/projections, at both commits.
"""

import collections
import json
import os
import pathlib
import subprocess
import sys

CLI = os.environ.get("PROJECTIONS_CLI", "projections")
MARKER = "<!-- projections-report -->"


def compare(projection, base, head, *options):
    return subprocess.run(
        [CLI, "compare", f"{base}..{head}", "-p", projection, "--trust", "--definition-revision", head, *options],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )


def last_line(text):
    lines = [line for line in text.splitlines() if line.strip()]
    return lines[-1].strip()[:300].replace("`", "'") if lines else "no message"


def report(definition, base, head, out):
    """Return (changed, Markdown) for one projection."""
    name, title = definition["id"], definition.get("title", definition["id"])
    result = compare(name, base, head, "--json")
    if result.returncode != 0:
        print(result.stderr, file=sys.stderr)
        return True, f"### {title}\n\nCould not be compared: `{last_line(result.stderr)}`\n"
    changes = json.loads(result.stdout)["comparison"]["changes"]
    if not changes:
        return False, ""
    counts = collections.Counter(change["status"] for change in changes)
    summary = ", ".join(f"{count} {status}" for status, count in sorted(counts.items()))

    missing = False
    for theme in ("light", "dark"):
        image = ["--focus", "changes", "--width", "1000", "--scale", "2", "--theme", theme]
        drawn = compare(name, base, head, *image, "--png", str(out / f"{name}.{theme}.png"))
        if drawn.returncode != 0:
            print(drawn.stderr, file=sys.stderr)
        missing = missing or not (out / f"{name}.{theme}.png").exists()
    page = compare(name, base, head, "--html", str(out / f"{name}.html"))
    if page.returncode != 0:
        print(page.stderr, file=sys.stderr)

    if missing:
        picture = "The picture could not be drawn; the job's log says why."
    else:
        picture = (
            "<picture>"
            f'<source media="(prefers-color-scheme: dark)" srcset="{{{{images}}}}/{name}.dark.png">'
            f'<img alt="What changed in {title}" src="{{{{images}}}}/{name}.light.png">'
            "</picture>"
        )
    return True, f"### {title}: {summary}\n\n<details open><summary>Picture</summary>\n\n{picture}\n\n</details>\n"


def main():
    if len(sys.argv) != 4:
        sys.exit(__doc__)
    base, head = (
        subprocess.check_output(["git", "rev-parse", "--verify", f"{revision}^{{commit}}"], text=True).strip()
        for revision in sys.argv[1:3]
    )
    out = pathlib.Path(sys.argv[3]).resolve()
    out.mkdir(parents=True)

    listed = json.loads(subprocess.check_output([CLI, "list", "--json"], text=True))
    sections, unchanged = [], []
    for projection in listed["projections"]:
        definition = projection["definition"]
        changed, section = report(definition, base, head, out)
        if changed:
            sections.append(section)
        else:
            unchanged.append(definition.get("title", definition["id"]))

    body = [MARKER, "## What this changes", ""]
    body += sections
    if unchanged:
        body.append(f"No change: {', '.join(unchanged)}.")
    (out / "comment.md").write_text("\n".join(body) + "\n")
    print("\n".join(body))

    if "GITHUB_OUTPUT" in os.environ:
        with open(os.environ["GITHUB_OUTPUT"], "a") as output:
            print(f"changed={'true' if sections else 'false'}", file=output)


if __name__ == "__main__":
    main()
