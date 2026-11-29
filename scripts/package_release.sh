#!/usr/bin/env bash
# Build the distributable GoWindowManager artifacts into dist/:
#   GoWindowManager-<version>.zip, GoWindowManager-<version>.dmg, SHA256SUMS
#
#   scripts/package_release.sh --upstream /path/to/Rectangle [--version X.Y.Z]
#                              [--release] [--out DIR] [--skip-checks]
#
# Steps: release_check.sh, universal (arm64+x86_64) build, signing, zip (ditto),
# dmg (hdiutil, with an Applications symlink), SHA-256 checksums.
#
# Version: the single source of truth is the git tag vX.Y.Z. Resolution order:
# --version, $RG_VERSION, the tag exactly on HEAD, else `git describe` (a
# snapshot such as 1.2.0-3-gabc1234). --release refuses anything but a vX.Y.Z tag
# on HEAD with a clean tree. The version is injected into the binary
# (`gowindowmanager version`) and Info.plist by build_app.sh.
#
# Signing (all optional; nothing is ever stored or invented):
#   RG_SIGN_IDENTITY   Developer ID Application identity, e.g.
#                      "Developer ID Application: Name (TEAMID)". Signs with the
#                      hardened runtime, a secure timestamp and
#                      packaging/GoWindowManager.entitlements. Unset: ad-hoc signature.
#   RG_NOTARY_PROFILE  notarytool keychain profile (xcrun notarytool
#                      store-credentials). Needs RG_SIGN_IDENTITY. Submits with
#                      --wait and staples. Unset: notarization is skipped.
#   RG_KEYCHAIN        Optional keychain path for notarytool (--keychain).
set -euo pipefail

die() { echo "package_release.sh: $*" >&2; exit 2; }
step() { echo; echo "==> $*"; }
usage() { sed -n '2,24p' "$0" | sed 's/^# \{0,1\}//'; }

upstream="${RECTANGLE_UPSTREAM:-}"
version="${RG_VERSION:-}"
out="dist"
release=0
skip_checks=0

while [ $# -gt 0 ]; do
	case "$1" in
	--upstream) [ $# -ge 2 ] || die "--upstream needs a value"; upstream="$2"; shift 2 ;;
	--version) [ $# -ge 2 ] || die "--version needs a value"; version="$2"; shift 2 ;;
	--out) [ $# -ge 2 ] || die "--out needs a value"; out="$2"; shift 2 ;;
	--release) release=1; shift ;;
	--skip-checks) skip_checks=1; shift ;;
	-h | --help) usage; exit 0 ;;
	*) die "unknown argument: $1 (see --help)" ;;
	esac
done

[ "$(uname -s)" = Darwin ] || die "must run on macOS"
for t in go lipo codesign ditto hdiutil shasum plutil git; do
	command -v "$t" >/dev/null 2>&1 || die "missing required tool: $t"
done

script_dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$script_dir/.." && pwd)
case "$out" in /*) ;; *) out="$PWD/$out" ;; esac
entitlements="$root/packaging/GoWindowManager.entitlements"
[ -f "$entitlements" ] || die "missing $entitlements"

sign_id="${RG_SIGN_IDENTITY:-}"
notary="${RG_NOTARY_PROFILE:-}"
[ -z "$notary" ] || [ -n "$sign_id" ] || die "RG_NOTARY_PROFILE needs RG_SIGN_IDENTITY: only Developer ID signed code can be notarized"
command -v xcrun >/dev/null 2>&1 || { [ -z "$notary" ] || die "RG_NOTARY_PROFILE is set but xcrun is missing"; }

# --- version -----------------------------------------------------------------
tag_re='^v[0-9]+\.[0-9]+\.[0-9]+$'
head_tag=$(git -C "$root" tag --points-at HEAD --list 'v*' | grep -E "$tag_re" | sort -V | tail -1 || true)
if [ -z "$version" ]; then
	if [ -n "$head_tag" ]; then
		version="${head_tag#v}"
	else
		version=$(git -C "$root" describe --tags --always 2>/dev/null || true)
		version="${version#v}"
		[ -n "$version" ] || version="0.0.0-dev"
	fi
fi
if [ "$release" -eq 1 ]; then
	[ -n "$head_tag" ] || die "--release needs a vX.Y.Z tag on HEAD (git tag vX.Y.Z)"
	[ "$version" = "${head_tag#v}" ] || die "--release version $version does not match tag $head_tag"
	[ -z "$(git -C "$root" status --porcelain)" ] || die "--release needs a clean working tree"
fi
echo "version: $version"
if [ -n "$sign_id" ]; then echo "signing: Developer ID ($sign_id)"; else echo "signing: ad hoc (RG_SIGN_IDENTITY not set)"; fi
if [ -n "$notary" ]; then echo "notarization: profile $notary"; else echo "notarization: skipped (RG_NOTARY_PROFILE not set)"; fi

# --- checks ------------------------------------------------------------------
if [ "$skip_checks" -eq 1 ]; then
	[ "$release" -eq 0 ] || die "--skip-checks cannot be combined with --release"
	step "release_check.sh skipped (--skip-checks)"
else
	[ -n "$upstream" ] || die "--upstream is required (or set RECTANGLE_UPSTREAM), or pass --skip-checks"
	step "release_check.sh"
	"$root/scripts/release_check.sh" --upstream "$upstream" --out "$out/release-check" ||
		die "release_check.sh failed; fix it before packaging"
fi

# --- build -------------------------------------------------------------------
work=$(mktemp -d "${TMPDIR:-/tmp}/gowindowmanager-package.XXXXXX")
trap 'rm -rf "$work"' EXIT INT TERM
mkdir -p "$out"
rm -f "$out/GoWindowManager-$version.zip" "$out/GoWindowManager-$version.dmg" "$out/SHA256SUMS"

step "build universal app bundle"
"$root/scripts/build_app.sh" --version "$version" --arch universal --adhoc-sign --out "$work/build" ||
	die "build_app.sh failed"
app="$work/build/GoWindowManager.app"
archs=$(lipo -archs "$app/Contents/MacOS/gowindowmanager")
echo "architectures: $archs"
case " $archs " in *" arm64 "*) ;; *) die "binary lacks arm64: $archs" ;; esac
case " $archs " in *" x86_64 "*) ;; *) die "binary lacks x86_64: $archs" ;; esac

# --- sign --------------------------------------------------------------------
notarize() { # notarize FILE
	local args=(--keychain-profile "$notary")
	[ -z "${RG_KEYCHAIN:-}" ] || args+=(--keychain "$RG_KEYCHAIN")
	xcrun notarytool submit "$1" "${args[@]}" --wait --output-format plist >"$work/notary.plist" ||
		{ cat "$work/notary.plist" >&2 || true; die "notarytool submit failed for $1"; }
	local status
	status=$(plutil -extract status raw "$work/notary.plist" 2>/dev/null || echo unknown)
	if [ "$status" != Accepted ]; then
		local id
		id=$(plutil -extract id raw "$work/notary.plist" 2>/dev/null || echo "")
		echo "notarization status: $status (submission $id); fetch the log with: xcrun notarytool log $id --keychain-profile $notary" >&2
		die "notarization of $1 was not accepted"
	fi
	echo "notarized: $1"
}

if [ -n "$sign_id" ]; then
	step "sign with Developer ID, hardened runtime"
	codesign --force --timestamp --options runtime --entitlements "$entitlements" --sign "$sign_id" "$app" ||
		die "codesign failed"
else
	step "ad hoc signature kept (see docs/release-checklist.md to enable Developer ID signing)"
fi
codesign --verify --deep --strict --verbose=2 "$app" || die "codesign verification failed"

if [ -n "$notary" ]; then
	step "notarize and staple the app"
	ditto -c -k --keepParent "$app" "$work/notarize.zip"
	notarize "$work/notarize.zip"
	xcrun stapler staple "$app" || die "stapler failed"
	xcrun stapler validate "$app" || die "stapler validate failed"
fi

# --- zip ---------------------------------------------------------------------
zip="$out/GoWindowManager-$version.zip"
step "zip -> $zip"
ditto -c -k --keepParent --sequesterRsrc "$app" "$zip" || die "ditto failed"

# --- dmg ---------------------------------------------------------------------
dmg="$out/GoWindowManager-$version.dmg"
step "dmg -> $dmg"
stage="$work/dmg"
mkdir -p "$stage"
ditto "$app" "$stage/GoWindowManager.app"
ln -s /Applications "$stage/Applications"
hdiutil create -quiet -volname "GoWindowManager $version" -srcfolder "$stage" -fs HFS+ -format UDZO -ov "$dmg" ||
	die "hdiutil create failed"
if [ -n "$sign_id" ]; then
	codesign --force --timestamp --sign "$sign_id" "$dmg" || die "signing the dmg failed"
fi
if [ -n "$notary" ]; then
	step "notarize and staple the dmg"
	notarize "$dmg"
	xcrun stapler staple "$dmg" || die "stapler failed on the dmg"
	xcrun stapler validate "$dmg" || die "stapler validate failed on the dmg"
fi

# --- checksums ---------------------------------------------------------------
step "checksums"
(cd "$out" && shasum -a 256 "GoWindowManager-$version.zip" "GoWindowManager-$version.dmg" >SHA256SUMS && cat SHA256SUMS)

echo
echo "done: $out"
if [ -z "$sign_id" ]; then
	echo "NOTE: ad hoc signed only; Gatekeeper will warn on other Macs. Not notarized."
fi
