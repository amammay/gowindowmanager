# Release checklist

Use this list to cut a release candidate. Each step links to the document that holds the detail. Record the commit and the macOS build for every native run.

## 1. Automated checks

Check out the pinned upstream Rectangle commit `adbc8a0` (see [PARITY.md](../PARITY.md#baseline-and-scope)), then run the release check from the repository root:

```sh
git clone --filter=blob:none --no-checkout https://github.com/rxhanson/Rectangle.git /tmp/rectangle-upstream
git -C /tmp/rectangle-upstream checkout adbc8a0560367a6c0a56b2e8ae6f39a24740ab14
scripts/release_check.sh --upstream /tmp/rectangle-upstream --out dist/release-check
```

The script runs gofmt, vet, build and tests (with and without cgo), the action parity and preference inventory checks against the pinned source, and the app bundle checks in [Packaging](#4-packaging-requirements). It exits non-zero on any FAIL. Attach the written report to the release candidate. Pass `--skip-bundle` only when the bundle is checked elsewhere, and say so in the release notes.

## 2. Opt-in native smoke suite

Run it from a terminal that has Accessibility access, on the macOS build being released:

```sh
GOWINDOWMANAGER_NATIVE_SMOKE=1 scripts/native_smoke.sh --out native-smoke-results
```

The separate opt-in tests for the settings window recorders, the welcome window and the relaunch route are described in the same document. Details, safety rules and the case list are in [docs/native-validation.md](native-validation.md#opt-in-native-smoke-suite). A SKIP or BLOCKED case is not a pass. Add a row for the run to the **Recorded runs** table in [docs/native-validation.md](native-validation.md#recorded-runs), with the commit, macOS build, passed and skipped cases, and the results file name.

## 3. Review open validation and parity

- **Pending native cases:** review the result table in [docs/native-validation.md](native-validation.md#native-cases). Any PENDING case is a known gap for this release, and the release notes should say which ones.
- **Partial parity:** review [PARITY.md](../PARITY.md), [docs/action-parity.tsv](action-parity.tsv) (rows with status `partial` or `pending`) and [docs/preference-inventory.tsv](preference-inventory.tsv) (rows with status other than supported). Each row links to its evidence or to an issue.
- **Tracker:** check the open items in [issue #22](https://github.com/amammay/gowindowmanager/issues/22) and state in the release notes which remain open.

## 4. Packaging requirements

- Architectures: the universal bundle must contain both `arm64` and `x86_64`. The release check and the workflow both verify this with `lipo -archs`.
- Minimum macOS: `LSMinimumSystemVersion` in `Info.plist` must match the value in the README's [Optional app bundle](../README.md#optional-app-bundle) section (currently 13.0).
- License notices: `Contents/Resources/LICENSE` and `Contents/Resources/THIRD_PARTY_NOTICES.md` must be byte-identical to `RECTANGLE-LICENSE.txt` and `THIRD_PARTY_NOTICES.md`.
- Signing: without credentials the bundle is signed ad hoc (`codesign --sign -`). Developer ID signing and notarization are implemented in `scripts/package_release.sh` and switch on by environment variable (see [Release packaging](#release-packaging)); an update channel is not implemented. Both are tracked in [issue #20](https://github.com/amammay/gowindowmanager/issues/20). Signing credentials stay outside source control; never commit them or put them in workflow files.
- The manual [app bundle workflow](../.github/workflows/app-bundle.yml) (`workflow_dispatch`) builds, lints the plist, checks architectures and the signature and uploads a zipped bundle. The full pipeline is [release.yml](../.github/workflows/release.yml).

### Inspect the built bundle

The release check builds the bundle in a temporary directory and deletes it. To look at one, build it again with ad hoc signing and run these read-only commands. Do not `open` the app, run `listen` from it, and do not run its binary without arguments, which inside a bundle starts `listen --menu-bar`: a running listener registers global shortcuts and can change the login item.

```sh
scripts/build_app.sh --arch universal --adhoc-sign --out dist/inspect
app=dist/inspect/GoWindowManager.app
plutil -lint "$app/Contents/Info.plist"
codesign --verify --deep --strict --verbose=2 "$app"
codesign -dv "$app"                                  # Signature=adhoc, flags include runtime
lipo -info "$app/Contents/MacOS/gowindowmanager"         # x86_64 and arm64
find "$app" -type f
"$app/Contents/MacOS/gowindowmanager" version
"$app/Contents/MacOS/gowindowmanager" --help
```

The bundle holds five files: `Info.plist`, `_CodeSignature/CodeResources`, the binary, `Resources/LICENSE` and `Resources/THIRD_PARTY_NOTICES.md`. It has no `.lproj` directories or loose UI assets on purpose. Translations are compiled in from `internal/localize/localizations_gen.go` (regenerate it with `python3 scripts/gen_localizations.py <upstream>/Rectangle/Localizable.xcstrings` and expect no diff), the menu images are embedded with `go:embed`, and the settings window is built in code. An untagged build has plist version `0.0.0` and reports the commit hash. These commands run only the host's slice; running the other one needs a matching Mac, or Rosetta for `x86_64` on Apple silicon.

## Release packaging

Version: the single source of truth is the git tag `vX.Y.Z` (no VERSION file to drift from the tag). `build_app.sh` injects it into the binary (`gowindowmanager version`) and `CFBundleShortVersionString`/`CFBundleVersion`. Untagged builds report `git describe` (for example `1.2.0-3-gabc1234`) and use its numeric part in the plist.

```sh
git tag v1.2.0                      # on a clean, checked-out release commit
scripts/package_release.sh --upstream /tmp/rectangle-upstream --release
```

This runs `release_check.sh`, builds the universal (arm64 + x86_64, `lipo`) app, signs it, and writes `dist/GoWindowManager-<version>.zip` (`ditto`), `dist/GoWindowManager-<version>.dmg` (`hdiutil`, with an `Applications` symlink) and `dist/SHA256SUMS`. Without `--release` any commit can be packaged as a snapshot. Every step fails the script with a message.

**Developer ID signing and notarization.** Both are off until you set these; the script never stores or requests credentials:

| Variable | Needs from you |
| --- | --- |
| `RG_SIGN_IDENTITY` | A *Developer ID Application* certificate (Apple Developer Program) installed in your keychain, for example `Developer ID Application: Name (TEAMID)`. Signs with the hardened runtime, a secure timestamp and `packaging/GoWindowManager.entitlements`. |
| `RG_NOTARY_PROFILE` | A notarytool keychain profile, created once with `xcrun notarytool store-credentials <name> --apple-id ... --team-id ... --password <app-specific password>`. Requires `RG_SIGN_IDENTITY`. The app and the dmg are submitted with `--wait` and stapled. |
| `RG_KEYCHAIN` | Optional keychain path (CI). |

```sh
RG_SIGN_IDENTITY="Developer ID Application: Name (TEAMID)" RG_NOTARY_PROFILE=gowindowmanager \
  scripts/package_release.sh --upstream /tmp/rectangle-upstream --release
```

The entitlements file is empty on purpose: Accessibility is a TCC grant, `SMAppService` login items need no entitlement for an unsandboxed app, the app only receives Apple events and the Go binary needs no JIT exceptions.

**Verify** a signed and notarized result (mount the dmg read-only, or unzip the zip, and check the app):

```sh
codesign --verify --deep --strict --verbose=2 GoWindowManager.app
codesign -dv --verbose=4 GoWindowManager.app 2>&1 | grep -E 'Authority|flags|Timestamp'   # flags include runtime
spctl -a -vv GoWindowManager.app            # accepted, source=Notarized Developer ID
xcrun stapler validate GoWindowManager.app  # also run it on the .dmg
shasum -a 256 -c SHA256SUMS
```

An ad hoc build shows `Signature=adhoc` and `spctl` rejects it; that is expected. Changing the signing identity changes the app's code identity, so macOS asks again for the Accessibility permission when moving from an ad hoc to a Developer ID build.

**CI.** `release.yml` runs the same script on `macos-latest` for a manual dispatch or a `vX.Y.Z` tag push, uploads the artifacts and, for tags, creates a draft GitHub release. Optional repository secrets (documented in the workflow header) enable signing; without them it produces ad hoc artifacts. It does not run while the repository's Actions billing is broken; use the script locally.

## 5. Before tagging

- [ ] `scripts/release_check.sh` passes on the release commit, with the report attached.
- [ ] Native smoke run recorded, with its results file, for the macOS build in the release notes.
- [ ] PENDING native cases and partial parity listed in the release notes.
- [ ] Bundle checks pass, or the app bundle workflow was run for this commit.
- [ ] README and PARITY.md match the behaviour being released.

## Continuous integration

`.github/workflows/ci.yml` runs on every pull request and push to `main`. The `macos` job runs `scripts/release_check.sh` against the pinned upstream commit (including the ad hoc signed bundle build) and uploads the report as the `release-check-report` artifact, then smoke-tests a Go installation; `linux-nocgo` runs gofmt, vet, build and tests with `CGO_ENABLED=0`; `action-parity` checks action parity, the preference inventory and the generated localizations. CI never grabs hotkeys, needs Accessibility or moves windows: native smoke tests are opt-in by environment variable and stay off. Signing, notarization and updates are not part of CI.
