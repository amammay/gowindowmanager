#!/bin/sh
# Build GoWindowManager.app: the gowindowmanager binary in a macOS app bundle, with the
# license notices. Run from anywhere; it builds from the repository root.
#
#   scripts/build_app.sh [--version X.Y.Z] [--arch arm64|amd64|universal]
#                        [--out dist] [--adhoc-sign]
#
# --version     Version string. Default: git describe --tags --always, or 0.0.0-dev
#               outside a git checkout. The binary reports it in full; the bundle's
#               CFBundleShortVersionString and CFBundleVersion use its dotted-integer
#               part before any '-' or '+' suffix (0.0.0 when there is none).
# --arch        arm64, amd64 or universal (both, joined with lipo). Default: the host.
# --out         Directory that receives GoWindowManager.app. Default: dist.
# --adhoc-sign  Sign the bundle ad hoc (codesign --sign -). Without it the bundle is
#               left unsigned. No other signing identity is ever used.
#
# The build needs macOS with Xcode Command Line Tools, Go and cgo.
set -eu

die() {
	echo "build_app.sh: $*" >&2
	exit 2
}

usage() {
	sed -n '2,17p' "$0" | sed 's/^# \{0,1\}//'
}

version=""
arch=""
out="dist"
adhoc=0

while [ $# -gt 0 ]; do
	case "$1" in
	--version)
		[ $# -ge 2 ] || die "--version needs a value"
		version="$2"
		shift 2
		;;
	--arch)
		[ $# -ge 2 ] || die "--arch needs a value"
		arch="$2"
		shift 2
		;;
	--out)
		[ $# -ge 2 ] || die "--out needs a value"
		out="$2"
		shift 2
		;;
	--adhoc-sign)
		adhoc=1
		shift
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

[ "$(uname -s)" = "Darwin" ] || die "this script builds a macOS app bundle and must run on macOS"
for tool in go lipo codesign plutil ditto; do
	command -v "$tool" >/dev/null 2>&1 || die "missing required tool: $tool"
done

if [ -z "$arch" ]; then
	case "$(uname -m)" in
	arm64) arch="arm64" ;;
	x86_64) arch="amd64" ;;
	*) die "unsupported host architecture: $(uname -m); pass --arch" ;;
	esac
fi
case "$arch" in
arm64 | amd64 | universal) ;;
*) die "--arch must be arm64, amd64 or universal, not: $arch" ;;
esac

script_dir=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$script_dir/.." && pwd)

# Resolve the output directory before changing into the repository root.
case "$out" in
/*) ;;
*) out="$PWD/$out" ;;
esac

if [ -z "$version" ]; then
	version=$(git -C "$root" describe --tags --always 2>/dev/null || true)
	version=${version#v}
	[ -n "$version" ] || version="0.0.0-dev"
fi
case "$version" in
*[!A-Za-z0-9._+-]* | "") die "version may use only letters, digits, '.', '_', '+' and '-': $version" ;;
esac
# The dotted-integer part that Info.plist requires: the whole version, or the part
# before a '-' or '+' suffix such as the commits-since-tag of git describe. A bare
# commit hash does not qualify.
short_version=$(printf '%s\n' "$version" | sed -nE 's/^([0-9]+(\.[0-9]+)*)([-+].*)?$/\1/p')
[ -n "$short_version" ] || short_version="0.0.0"

# The deployment target is the oldest macOS this build runs on. It is the Go
# toolchain's floor (Go 1.26 and later need macOS 13) and the highest availability
# guard in native_system_darwin.m is for macOS 13 as well.
min_macos="13.0"
export MACOSX_DEPLOYMENT_TARGET="$min_macos"

work=$(mktemp -d "${TMPDIR:-/tmp}/gowindowmanager-build.XXXXXX")
trap 'rm -rf "$work"' EXIT INT TERM

build_slice() {
	goarch="$1"
	dest="$2"
	(
		cd "$root"
		GOOS=darwin GOARCH="$goarch" CGO_ENABLED=1 \
			go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$dest" .
	)
}

echo "building gowindowmanager $version for $arch"
binary="$work/gowindowmanager"
case "$arch" in
arm64) build_slice arm64 "$binary" ;;
amd64) build_slice amd64 "$binary" ;;
universal)
	build_slice arm64 "$work/gowindowmanager-arm64"
	build_slice amd64 "$work/gowindowmanager-amd64"
	lipo -create -output "$binary" "$work/gowindowmanager-arm64" "$work/gowindowmanager-amd64"
	;;
esac

app="$out/GoWindowManager.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$binary" "$app/Contents/MacOS/gowindowmanager"
chmod 755 "$app/Contents/MacOS/gowindowmanager"

plist="$app/Contents/Info.plist"
cat >"$plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en</string>
	<key>CFBundleDisplayName</key>
	<string>GoWindowManager</string>
	<key>CFBundleExecutable</key>
	<string>gowindowmanager</string>
	<key>CFBundleIdentifier</key>
	<string>io.github.amammay.gowindowmanager</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>GoWindowManager</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>$short_version</string>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>gowindowmanager</string>
			</array>
		</dict>
	</array>
	<key>CFBundleVersion</key>
	<string>$short_version</string>
	<key>LSApplicationCategoryType</key>
	<string>public.app-category.productivity</string>
	<key>LSMinimumSystemVersion</key>
	<string>$min_macos</string>
	<key>LSUIElement</key>
	<true/>
	<key>NSHumanReadableCopyright</key>
	<string>Copyright (c) 2026 Alex Mammay (MIT License). Based on Rectangle by Ryan Hanson (MIT License); see THIRD_PARTY_NOTICES.md.</string>
	<key>NSPrincipalClass</key>
	<string>NSApplication</string>
</dict>
</plist>
PLIST
plutil -lint "$plist" >/dev/null

# The project's MIT license ships as Resources/LICENSE. Rectangle's MIT license
# text is reproduced in full in the third-party notices next to it.
cp "$root/LICENSE" "$app/Contents/Resources/LICENSE"
cp "$root/THIRD_PARTY_NOTICES.md" "$app/Contents/Resources/THIRD_PARTY_NOTICES.md"

if [ "$adhoc" -eq 1 ]; then
	codesign --force --sign - --options runtime "$app"
	echo "ad hoc signed: $app"
else
	echo "unsigned: $app (pass --adhoc-sign to sign ad hoc)"
fi

echo "built $app"
