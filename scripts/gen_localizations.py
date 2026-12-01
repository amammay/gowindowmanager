#!/usr/bin/env python3
"""Generate internal/localize/localizations_gen.go from upstream Rectangle's String Catalog.

Usage: python3 scripts/gen_localizations.py /path/to/Rectangle/Localizable.xcstrings

The output is written to internal/localize/localizations_gen.go. The
catalog must be from Rectangle commit adbc8a0560367a6c0a56b2e8ae6f39a24740ab14.

Keys are the English strings the desktop UI shows, which are also the catalog keys.
They come from two places, read here so the list is not kept twice:

- internal/localize/keys.go: the var localizationKeys list of fixed UI strings.
- menu_actions.go: the display and displayName literals of the window-action rows
  and categories. Rows excluded from the menu are skipped, as the menu never shows
  them.

For each key the table keeps units whose state is "translated" or "needs_review"
(Xcode ships both, so upstream's app shows them). Units in other states (new) are not
shipped, so those languages show English. The
English entry is not shipped either, because English is the key itself. A translation
whose placeholders differ from the key's (printf specifiers and the frontmost.app
placeholder, compared as multisets) is dropped and reported on stderr. Keys with no
catalog entry are reported and stay English.

The output lists the catalog's language codes and the translations per key, and
contains no path or time, so it is reproducible: the CI job runs this script and
fails on a git diff.
"""

import json
import re
import sys
from pathlib import Path

SOURCE_COMMIT = "adbc8a0560367a6c0a56b2e8ae6f39a24740ab14"
REPO = Path(__file__).resolve().parent.parent
OUTPUT = REPO / "internal" / "localize" / "localizations_gen.go"

PLACEHOLDER = re.compile(
    r"%(?:\d+\$)?[-+ 0#]*\d*(?:\.\d+)?(?:hh|h|ll|l|z|t|j|q|L)?[@dDuUxXoOfeEgGcCsSpaiF]"
    r"|frontmost\.app"
)
GO_STRING = r'"((?:[^"\\\n]|\\.)*)"'
MENU_ROW = re.compile(
    r'\{upstream: "[^"]*", display: ' + GO_STRING + r', category: "[^"]*", '
    r"firstInGroup: (?:true|false), excludedFromMenu: (true|false)\}"
)
MENU_CATEGORY = re.compile(r"displayName: " + GO_STRING)


def go_unquote(raw: str) -> str:
    """Decodes the body of a Go interpreted string literal the way JSON decodes it."""
    return json.loads('"' + raw + '"')


def go_quote(text: str) -> str:
    """Encodes text as a Go string literal. JSON escapes are valid Go escapes."""
    return json.dumps(text, ensure_ascii=False)


def fail(message: str) -> None:
    print(f"gen_localizations: {message}", file=sys.stderr)
    sys.exit(1)


def used_keys() -> list[str]:
    keys_source = (REPO / "internal" / "localize" / "keys.go").read_text(encoding="utf-8")
    block = re.search(r"var localizationKeys = \[\]string\{\n(.*?)\n\}", keys_source, re.S)
    if not block:
        fail("internal/localize/keys.go has no localizationKeys list")
    keys = [go_unquote(raw) for raw in re.findall(GO_STRING, block.group(1))]

    menu_source = (REPO / "menu_actions.go").read_text(encoding="utf-8")
    rows = list(MENU_ROW.finditer(menu_source))
    if len(rows) != menu_source.count("{upstream: "):
        fail("menu_actions.go has a window-action row this script does not read")
    for row in rows:
        display, excluded = go_unquote(row.group(1)), row.group(2) == "true"
        if display and not excluded:
            keys.append(display)
    keys.extend(go_unquote(raw) for raw in MENU_CATEGORY.findall(menu_source))
    return sorted({key for key in keys if key})


def placeholders(text: str) -> list[str]:
    # %1$@ and %@ are the same placeholder: positions only reorder the arguments.
    return sorted(re.sub(r"%\d+\$", "%", found) for found in PLACEHOLDER.findall(text))


def main() -> int:
    if len(sys.argv) != 2:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    catalog = json.loads(Path(sys.argv[1]).read_text(encoding="utf-8"))
    strings = catalog["strings"]
    languages = sorted({lang for entry in strings.values() for lang in entry.get("localizations", {})})

    table: dict[str, dict[str, str]] = {}
    dropped = []
    missing = []
    for key in used_keys():
        entry = strings.get(key)
        if entry is None:
            missing.append(key)
            continue
        localizations = entry.get("localizations", {})
        translations = {}
        for lang in sorted(localizations):
            if lang == "en":
                continue
            unit = localizations[lang].get("stringUnit", {})
            # Xcode compiles needs_review values into the app's strings, so upstream
            # shows them; only untranslated ("new") units are left out.
            if unit.get("state") not in ("translated", "needs_review"):
                continue
            value = unit.get("value", "")
            if not value:
                dropped.append(f"{key!r} [{lang}]: empty")
                continue
            if placeholders(value) != placeholders(key):
                dropped.append(f"{key!r} [{lang}]: placeholders {placeholders(value)} differ from {placeholders(key)}")
                continue
            translations[lang] = value
        if translations:
            table[key] = translations

    for key in missing:
        print(f"gen_localizations: no catalog entry, stays English: {key!r}", file=sys.stderr)
    for note in dropped:
        print(f"gen_localizations: dropped {note}", file=sys.stderr)

    out = [
        f"// Code generated by scripts/gen_localizations.py from Rectangle commit {SOURCE_COMMIT}. DO NOT EDIT.",
        "",
        "//lint:file-ignore ST1018 upstream strings keep their literal format characters",
        "",
        "package localize",
        "",
        "// localizationLanguages are the language codes of upstream's String Catalog. A",
        "// preferred language resolves to one of them, see resolveLanguage.",
        "var localizationLanguages = []string{",
    ]
    out += [f"\t{go_quote(lang)}," for lang in languages]
    out += [
        "}",
        "",
        "// localizationTable maps each English key to its translations, one row per catalog",
        "// language, sorted by code. The English text is the key itself, and a language without",
        "// a row shows it. The rows are positional, so gofmt leaves them as written.",
        "var localizationTable = map[string][]localizedText{",
    ]
    for key in sorted(table):
        out.append(f"\t{go_quote(key)}: {{")
        out += [f"\t\t{{{go_quote(lang)}, {go_quote(value)}}}," for lang, value in sorted(table[key].items())]
        out.append("\t},")
    out.append("}")
    OUTPUT.write_text("\n".join(out) + "\n", encoding="utf-8")
    print(f"gen_localizations: wrote {OUTPUT.name} with {len(table)} keys, {len(languages)} languages, {len(dropped)} dropped")
    return 0


if __name__ == "__main__":
    sys.exit(main())
