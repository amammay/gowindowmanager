# Release checklist

Use this list to cut a release candidate. Each step links to the document that holds the detail. Record the commit and the macOS build for every native run.

## 1. Automated checks

Check out the pinned upstream Rectangle commit `875182d` (see [PARITY.md](../PARITY.md#baseline-and-scope)), then run the release check from the repository root:

```sh
git clone --filter=blob:none --no-checkout https://github.com/rxhanson/Rectangle.git /tmp/rectangle-upstream
git -C /tmp/rectangle-upstream checkout 875182d2690e4b8fdf485467b31a3233d630581f
scripts/release_check.sh --upstream /tmp/rectangle-upstream --out dist/release-check
```

The script runs gofmt, vet, build and tests (with and without cgo), the action parity and preference inventory checks against the pinned source, and the app bundle checks in [Packaging](#4-packaging-requirements). It exits non-zero on any FAIL. Attach the written report to the release candidate. Pass `--skip-bundle` only when the bundle is checked elsewhere, and say so in the release notes.

## 2. Opt-in native smoke suite

Run it from a terminal that has Accessibility access, on the macOS build being released:

```sh
RECTANGLEGO_NATIVE_SMOKE=1 scripts/native_smoke.sh --out native-smoke-results
```

Details, safety rules and the case list are in [docs/native-validation.md](native-validation.md#opt-in-native-smoke-suite). A SKIP or BLOCKED case is not a pass. Add a row for the run to the **Recorded runs** table in [docs/native-validation.md](native-validation.md#recorded-runs), with the commit, macOS build, passed and skipped cases, and the results file name.

## 3. Review open validation and parity

- **Pending native cases:** review the result table in [docs/native-validation.md](native-validation.md#native-cases). Any PENDING case is a known gap for this release, and the release notes should say which ones.
- **Partial parity:** review [PARITY.md](../PARITY.md), [docs/action-parity.tsv](action-parity.tsv) (rows with status `partial` or `pending`) and [docs/preference-inventory.tsv](preference-inventory.tsv) (rows with status other than supported). Each row links to its evidence or to an issue.
- **Tracker:** check the open items in [issue #22](https://github.com/amammay/gowindowmanager/issues/22) and state in the release notes which remain open.

## 4. Packaging requirements

- Architectures: the universal bundle must contain both `arm64` and `x86_64`. The release check and the workflow both verify this with `lipo -archs`.
- Minimum macOS: `LSMinimumSystemVersion` in `Info.plist` must match the value in the README's [Optional app bundle](../README.md#optional-app-bundle) section (currently 13.0).
- License notices: `Contents/Resources/LICENSE` and `Contents/Resources/THIRD_PARTY_NOTICES.md` must be byte-identical to `RECTANGLE-LICENSE.txt` and `THIRD_PARTY_NOTICES.md`.
- Signing: the bundle is signed ad hoc with `--adhoc-sign` (`codesign --sign -`). Developer ID signing and notarization are **not implemented**, and neither is an update channel. Both are tracked in [issue #20](https://github.com/amammay/gowindowmanager/issues/20). Signing credentials stay outside source control; never commit them or put them in workflow files.
- Build the bundle with `scripts/build_app.sh --arch universal --adhoc-sign --out dist`, or run the manual [app bundle workflow](../.github/workflows/app-bundle.yml) (`workflow_dispatch`). The workflow builds, lints the plist, checks architectures and the signature, runs `rectanglego version`, and uploads the zipped bundle as an artifact.

## 5. Before tagging

- [ ] `scripts/release_check.sh` passes on the release commit, with the report attached.
- [ ] Native smoke run recorded, with its results file, for the macOS build in the release notes.
- [ ] PENDING native cases and partial parity listed in the release notes.
- [ ] Bundle checks pass, or the app bundle workflow was run for this commit.
- [ ] README and PARITY.md match the behaviour being released.

## Continuous integration

`.github/workflows/ci.yml` runs on every pull request and push to `main`. The `macos` job runs `scripts/release_check.sh` against the pinned upstream commit (including the unsigned ad hoc bundle build) and uploads the report as the `release-check-report` artifact; `linux-nocgo` runs gofmt, vet and tests with `CGO_ENABLED=0`. CI never grabs hotkeys, needs Accessibility or moves windows: native smoke tests are opt-in by environment variable and stay off. Signing, notarization and updates are not part of CI.
