#!/usr/bin/env bash
# Release checks for GoWindowManager. Run from anywhere; it checks the repository
# it lives in. No network access: the upstream Rectangle checkout is passed in.
#
#   scripts/release_check.sh --upstream /path/to/Rectangle [--skip-bundle] [--out DIR]
#
# --upstream     Rectangle source root (contains Rectangle/WindowAction/WindowAction.swift
#                and Rectangle/Config/Defaults.swift). Required unless RECTANGLE_UPSTREAM is set.
#                It should be a checkout of the pinned commit adbc8a0 (see PARITY.md).
# --skip-bundle  Skip the app bundle build and its checks.
# --out DIR      Also write the whole report to DIR/release-check-<UTC timestamp>.md.
#
# Each check prints PASS or FAIL with its name. The exit status is non-zero if any
# check failed. The validation and divergence summary at the end is report-only.
set -euo pipefail

PIN="adbc8a0560367a6c0a56b2e8ae6f39a24740ab14"

die() {
	echo "release_check.sh: $*" >&2
	exit 2
}

usage() {
	sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//'
}

upstream="${RECTANGLE_UPSTREAM:-}"
skip_bundle=0
out_dir=""

while [ $# -gt 0 ]; do
	case "$1" in
	--upstream)
		[ $# -ge 2 ] || die "--upstream needs a value"
		upstream="$2"
		shift 2
		;;
	--skip-bundle)
		skip_bundle=1
		shift
		;;
	--out)
		[ $# -ge 2 ] || die "--out needs a value"
		out_dir="$2"
		shift 2
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		die "unknown argument: $1 (see --help)"
		;;
	esac
done

[ -n "$upstream" ] || die "--upstream is required (or set RECTANGLE_UPSTREAM)"
upstream_abs=$(cd -- "$upstream" 2>/dev/null && pwd) || die "not a directory: $upstream"

if [ -n "$out_dir" ]; then
	case "$out_dir" in
	/*) ;;
	*) out_dir="$PWD/$out_dir" ;;
	esac
fi

script_dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$script_dir/.." && pwd)
cd "$root"

work=$(mktemp -d "${TMPDIR:-/tmp}/gowindowmanager-release.XXXXXX")
trap 'rm -rf "$work"' EXIT INT TERM
report="$work/report.md"
: >"$report"

failures=0
step_no=0
STEP_OK=1

say() {
	printf '%s\n' "$*"
	printf '%s\n' "$*" >>"$report"
}

# run_step NAME COMMAND...  Runs the command, records PASS or FAIL, and never
# exits the script. STEP_OK is 1 on PASS and 0 on FAIL.
run_step() {
	local name="$1"
	shift
	step_no=$((step_no + 1))
	local log="$work/step-$step_no.log"
	if "$@" >"$log" 2>&1; then
		STEP_OK=1
		say "PASS $name"
	else
		STEP_OK=0
		failures=$((failures + 1))
		say "FAIL $name"
		{
			echo "----- output of $name -----"
			cat "$log"
			echo "----- end -----"
		} >>"$report"
		tail -n 25 "$log" | while IFS= read -r line; do say "    $line"; done
	fi
	return 0
}

gofmt_clean() {
	local out
	out=$(gofmt -l .)
	if [ -n "$out" ]; then
		printf '%s\n' "$out"
		return 1
	fi
}

check_upstream() {
	local f
	for f in Rectangle/WindowAction/WindowAction.swift Rectangle/Config/Defaults.swift; do
		[ -f "$upstream_abs/$f" ] || {
			echo "missing $upstream_abs/$f"
			return 1
		}
	done
}

check_archs() {
	local archs
	archs=$(lipo -archs "$1") || return 1
	echo "architectures: $archs"
	case " $archs " in *" arm64 "*) ;; *)
		echo "missing arm64"
		return 1
		;;
	esac
	case " $archs " in *" x86_64 "*) ;; *)
		echo "missing x86_64"
		return 1
		;;
	esac
}

check_license_files() {
	local res="$1/Contents/Resources" failed=0
	cmp -s "$root/RECTANGLE-LICENSE.txt" "$res/LICENSE" || {
		echo "Resources/LICENSE differs from RECTANGLE-LICENSE.txt"
		failed=1
	}
	cmp -s "$root/THIRD_PARTY_NOTICES.md" "$res/THIRD_PARTY_NOTICES.md" || {
		echo "Resources/THIRD_PARTY_NOTICES.md differs from THIRD_PARTY_NOTICES.md"
		failed=1
	}
	return "$failed"
}

check_min_version() {
	local plist_min readme_min
	plist_min=$(plutil -extract LSMinimumSystemVersion raw "$1") || return 1
	readme_min=$(sed -n 's/.*The minimum system is macOS \([0-9][0-9.]*\).*/\1/p' "$root/README.md" | sed -n '1p')
	echo "Info.plist LSMinimumSystemVersion: $plist_min; README: ${readme_min:-not stated}"
	[ -n "$readme_min" ] && [ "$plist_min" = "$readme_min" ]
}

say "# Release check"
say ""
say "- repository: $root"
say "- upstream: $upstream_abs"
say "- date (UTC): $(date -u '+%Y-%m-%d %H:%M:%S')"
say ""

if head_rev=$(git -C "$upstream_abs" rev-parse HEAD 2>/dev/null); then
	if [ "$head_rev" != "$PIN" ]; then
		say "WARN upstream HEAD is $head_rev, not the pinned $PIN"
	fi
fi

say "## Source and parity"
run_step "gofmt -l ." gofmt_clean
run_step "go vet ./..." go vet ./...
run_step "go build ./..." go build ./...
run_step "CGO_ENABLED=0 go build ./..." env CGO_ENABLED=0 go build ./...
run_step "go test -count=1 ./..." go test -count=1 ./...
run_step "CGO_ENABLED=0 go test -count=1 ./..." env CGO_ENABLED=0 go test -count=1 ./...
run_step "upstream source files present" check_upstream
run_step "action parity" python3 scripts/check_action_parity.py "$upstream_abs/Rectangle/WindowAction/WindowAction.swift"
run_step "preference inventory" python3 scripts/check_preference_inventory.py "$upstream_abs/Rectangle/Config/Defaults.swift"

say ""
say "## App bundle"
if [ "$skip_bundle" -eq 1 ]; then
	say "SKIP app bundle checks (--skip-bundle)"
else
	dist="$work/dist"
	app="$dist/GoWindowManager.app"
	run_step "build_app.sh --arch universal --adhoc-sign" scripts/build_app.sh --arch universal --adhoc-sign --out "$dist"
	if [ "$STEP_OK" -eq 1 ]; then
		run_step "Info.plist lint" plutil -lint "$app/Contents/Info.plist"
		run_step "binary has arm64 and x86_64" check_archs "$app/Contents/MacOS/gowindowmanager"
		run_step "codesign --verify --deep --strict" codesign --verify --deep --strict "$app"
		run_step "license files match the repository" check_license_files "$app"
		run_step "LSMinimumSystemVersion matches README" check_min_version "$app/Contents/Info.plist"
		run_step "gowindowmanager version" "$app/Contents/MacOS/gowindowmanager" version
	else
		say "SKIP bundle checks after a failed build"
	fi
fi

say ""
say "## Validation and divergence summary (report only)"
summary_script='
import csv, pathlib, re, sys

root = pathlib.Path(sys.argv[1])

counts, pending, in_results = {}, [], False
for line in (root / "docs/native-validation.md").read_text(encoding="utf-8").splitlines():
    if not line.startswith("|"):
        in_results = False
        continue
    cells = [c.strip() for c in line.strip().strip("|").split("|")]
    if cells[0] == "Case" and len(cells) > 1 and cells[1] == "Status":
        in_results = True
        continue
    if in_results and re.fullmatch(r"[A-Z]{2}-\d{2}", cells[0]) and len(cells) > 1:
        counts[cells[1]] = counts.get(cells[1], 0) + 1
        if cells[1] == "PENDING":
            pending.append(cells[0])

def fmt(c):
    return ", ".join(f"{k} {v}" for k, v in sorted(c.items())) or "none"

print("Native case results (docs/native-validation.md, results table): " + fmt(counts))
print("Pending native cases: " + (", ".join(pending) or "none"))

def tsv(path, column):
    with open(root / path, newline="", encoding="utf-8") as handle:
        rows = list(csv.DictReader(handle, delimiter="\t"))
    c = {}
    for row in rows:
        c[row[column]] = c.get(row[column], 0) + 1
    return len(rows), c

n, c = tsv("docs/action-parity.tsv", "status")
print(f"Action parity (docs/action-parity.tsv): {n} actions: " + fmt(c))
n, c = tsv("docs/preference-inventory.tsv", "status")
print(f"Preference inventory (docs/preference-inventory.tsv): {n} preferences: " + fmt(c))
'
if summary=$(python3 -c "$summary_script" "$root"); then
	while IFS= read -r line; do say "$line"; done <<<"$summary"
else
	say "summary unavailable (could not read the validation or parity files)"
fi

say ""
if [ "$failures" -eq 0 ]; then
	say "Result: all checks passed"
	status=0
else
	say "Result: $failures check(s) FAILED"
	status=1
fi

if [ -n "$out_dir" ]; then
	mkdir -p "$out_dir"
	written="$out_dir/release-check-$(date -u '+%Y%m%d-%H%M%S').md"
	cp "$report" "$written"
	echo "wrote $written"
fi

exit "$status"
