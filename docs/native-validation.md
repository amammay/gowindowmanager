# Native validation runbook

This is an opt-in manual matrix for macOS Accessibility and Carbon behavior. It is deliberately separate from CI: routine tests use fake windows/displays and never move a real window or register a real global shortcut.

**Current status: AX-01, AX-02, HK-01, AN-01 and AN-03 pass through the automated suite on windows and helpers the script creates (see the results tables); AX-03, AX-04 and AN-02 are still PENDING, and real third-party apps and shortcut owners stay manual.** The first full run of the suite was on 2026-11-20. The opt-in suite below ran on commit `7a3f3ed` (macOS 27.2.1, build 26B131, Mac16,11, TextEdit 1.21, one 2560x1440 display with visible 2560x1329 at 0,30): cases 1 (five one-shot placements), 2 (listener repeat cycle, Return and Right), 3 (restore), 5 (animation intermediate frames), 6 (URL delivery) and 8 (single instance) passed, each within the 2-point tolerance; cases 4 (Calculator, `--include-apps` only) and 7 (cooperative neighbour resize) were skipped by their own guards. Later runs added cases 9 (AX-02, 2026-11-23), 10 (AN-01 and AN-03, 2026-11-23), 11 (HK-01, 2026-11-23) and 12 through 17. Case 15, added on 2026-11-25, verifies the drag-snap footprint (fade, blur, `blurAppearance`), the minimum window size notice and the stack badge list panel on hardware; see [Native panel cases](#native-panel-cases). A passing fake-backend test confirms only the simulated behavior, not the macOS Accessibility or Carbon result.

## Record the test environment

Copy these fields into the results for each run:

```text
Run date/time and tester:
Repository commit:
macOS version and build:
Mac model:
Terminal/launcher app and version (the process running gowindowmanager):
Accessibility permission state for that app:
Test application and version:
Display count, resolution, scale, arrangement, and primary display:
Keyboard layout and known shortcut owners:
Case ID and status (PENDING / PASS / FAIL / BLOCKED):
Command/configuration used:
Observed stdout/stderr:
Requested and observed window frame (if applicable):
Focus/history observations:
Notes or screenshots:
```

Run only on a disposable or unimportant window, with permission from the machine owner. Capture its original position and size and be ready to restore it manually. Do not run this matrix automatically in CI. Do not reset the full macOS privacy database to prepare a case.

Build from the repository root on macOS with cgo and Xcode Command Line Tools:

```sh
go build -o ./gowindowmanager .
```

For one-shot checks, enter a delayed command in the terminal (for example, `sleep 5; ./gowindowmanager left-half`), then focus the selected test window before the delay ends. Repeat the delay and refocus for each action; otherwise the terminal may be the frontmost application. For Carbon checks, `./gowindowmanager listen` stays in the foreground until Ctrl-C or SIGTERM. The default listener bindings are Control+Option+Left, Control+Option+Right, and Control+Option+Return. The CLI does not print requested or observed frame coordinates; derive the requested frame from the display geometry and measure the observed frame separately. Configuration files used below are temporary and can be removed after the run.

## Native cases

| ID | Status | Scenario | Procedure and expected observation |
| --- | --- | --- | --- |
| AX-01 | PASS (automated) | Resizable app | Focus a normal resizable document window in an app you can safely move. Run delayed `left-half` and `maximize` commands, refocusing the test window before each runs. Record each requested and observed frame, CLI output, and whether focus stays where expected. A verified placement should complete without an error and the observed frame should match the requested frame within the implementation's 2-point tolerance. Restore the test window manually. |
| AX-02 | PASS (automated) | Fixed-size or constrained app/window | Focus a known fixed-size window or an app/window with a minimum or maximum size constraint, then run `./gowindowmanager maximize` or another action that conflicts with that constraint. Record whether the Accessibility call is rejected, whether the app accepts a different frame, and the exact CLI error. If the window is readable but differs from the request by more than 2 points in any coordinate or dimension, the expected program outcome is a constrained-placement error that prints the requested and actual frames in points. Compare both frames with the visible placement. It must not be reported as a successful exact placement. A one-shot process has no history, so this case does not validate session restore/history. `scripts/native_smoke.sh` case 9 automates this with a fixed-size window and a minimum-size window that the script itself creates, so it needs no `--include-apps` and touches no other app's windows; the manual procedure above still applies to real app windows. |
| AX-03 | PENDING | Accessibility denied, then re-granted | Use a disposable macOS user or a terminal app whose Accessibility permission can safely be toggled. In System Settings → Privacy & Security → Device Control and Data Access (called Accessibility on earlier macOS versions), turn off access for the app running `gowindowmanager`. Run a delayed `left-half` command and focus the test window before it runs. Expected: an actionable permission error and no window change. Re-enable access in the same settings pane; restart the terminal app if macOS requires it, then repeat. Expected: the command proceeds to placement. Record the app identity shown in settings and any restart requirement. Restore the permission to its original state after the case. Avoid broad `tccutil reset` commands. For a running `listen`, also record that the log shows `Accessibility access was revoked` within about a second of the toggle and `granted again` after re-enabling (`accessibilityMonitor`, unit-tested with fakes; the live toggle stays manual). |
| AX-04 | PENDING | Display with a negative origin | In Displays settings, arrange a secondary display to the left of or above the primary display. Put the test window on one display, run a delayed `next-display` command, refocus the test window before it runs, and record the layout plus the requested/observed frames. Expected: the window transfers to the next display in the documented top-to-bottom/left-to-right ordering and remains within the selected visible frame where the action permits. Repeat with the secondary display on the other negative-origin axis if available. Restore the original display arrangement and window position afterward. |
| HK-01 | PASS (automated) | Carbon exclusive shortcut conflict and rollback report | Use a disposable user/session and a known shortcut owner such as Rectangle. Arrange for Control+Option+Left to be occupied. Create a temporary legacy config with a low-collision first binding and the known conflict second, then run the listener with that config. Expected: startup fails at shortcut 2 and reports that no shortcuts were kept registered when Carbon reports rollback success; record any rollback OSStatus error instead. If the first binding itself conflicts, choose another unused combination and repeat. Record whether the conflict is detected at all: macOS or non-exclusive owners may not report every conflict. After the failed startup, run a listener configured only with the first binding; successful registration is evidence that it is available again. This does not prove rollback within the original process, because that process has exited. If the conflict is not detected or the follow-up binding cannot be registered, record the outcome rather than marking a pass. Stop any test listener with Ctrl-C and remove the temporary file. Case 11 of `scripts/native_smoke.sh` automates this procedure, with a helper as the exclusive owner of Control+Option+Left in place of a real shortcut owner; the manual procedure above still applies to a real owner such as Rectangle. |

For HK-01, this shell setup uses a distinctive first binding followed by the default Left conflict, then checks the first binding alone. Stop the follow-up listener with Ctrl-C before cleanup. If interrupted earlier, remove the temporary file named in `$conflict_config`:

```sh
conflict_config=$(mktemp "${TMPDIR:-/tmp}/gowindowmanager-conflict.XXXXXX")
cat > "$conflict_config" <<'EOF'
{"shortcuts":[{"key":"F20","modifiers":["Control","Option","Shift","Command"],"action":"left-half"},{"key":"Left","modifiers":["Control","Option"],"action":"right-half"}]}
EOF
./gowindowmanager listen --config "$conflict_config"
cat > "$conflict_config" <<'EOF'
{"shortcuts":[{"key":"F20","modifiers":["Control","Option","Shift","Command"],"action":"left-half"}]}
EOF
./gowindowmanager listen --config "$conflict_config"
rm -f "$conflict_config"
```

For AX-01 through AX-04, record before/after focus and window frames, any Accessibility error text, and whether the app or window disappeared during the operation. If a focused window becomes unreadable or the target app exits, record the exact case and stop repeating it; this runbook does not prescribe recovery of a real app's state.

Record one result row per case; use separate rows for different machines, app versions, or display layouts:

| Case | Status | Date | Commit / macOS build | Observed output, frame, and evidence |
| --- | --- | --- | --- | --- |
| AX-01 | PASS | 2026-11-20 | `7a3f3ed` / 27.2.1 (26B131) | Automated by `scripts/native_smoke.sh` case 1 on TextEdit 1.21: `left-half` requested 0,30,1280,1329 and observed 0,30,1280,1328; `right-half` 1280,30,1280,1329 → 1280,30,1280,1328; `maximize` 0,30,2560,1329 → 0,30,2560,1328; `top-left` 0,30,1280,664.5 → 0,30,1280,664; `center` 1030,494.5,500,400 → 1030,495,500,400. All within 2 points, exit 0, no output. Listener repeat, restore, URL delivery, animation and single-instance cases also passed in the same run. |
| AX-02 | PASS | 2026-11-23 | `13c6793` + smoke case 9 / 27.2.1 (26B131) | Automated by `scripts/native_smoke.sh` case 9 on windows the script's helper creates, one 2560x1440 display with visible frame 0,30 2560x1329. 9a: a non-resizable window (content 640x420, frame 640x452) at 960,250 given one-shot `maximize` kept its size and was centered at 960,469 (exit 0), as the fixed-size mover does. 9b: a resizable window with a 1700x900 minimum given one-shot `left-half` (requested 0,30 1280x1329) ended at 0,30 1700x1328, and the CLI reported `window manager constrained placement` (exit 2). The two sub-cases passed in separate runs; in other runs a sub-case was BLOCKED because the Claude desktop app took focus before the command, and the guard then did not run `gowindowmanager`. Real third-party fixed-size apps are still manual. |
| AX-03 | PENDING |  |  |  |
| AX-04 | PENDING |  |  |  |
| HK-01 | PASS | 2026-11-23 | `55e1d1b` + case 11 (uncommitted) / 27.2.1 (26B131) | Automated by `scripts/native_smoke.sh` case 11 with the smoke helper as the exclusive Carbon owner of Control+Option+Left (`RegisterEventHotKey` with `kEventHotKeyExclusive`). A listener with the legacy config (F20 with Control+Option+Shift+Command, then Control+Option+Left) exited 2 with `could not register shortcut 2 (OSStatus -9878). Check for a macOS or app shortcut conflict; no shortcuts were kept registered`. After the helper stopped, a listener with the F20 binding alone started and was still running about 1 s later with no registration error. As the manual procedure notes, this does not prove the rollback inside the first process, which had exited. A real third-party owner such as Rectangle is still manual. Results file `native-smoke-20261123-102437.md`. |

## Experimental animation smoke test

Use a temporary versioned listener config with `experimentalWindowAnimations` enabled, `windowSnapping` disabled, and available shortcuts for `left-half`, `right-half` and `restore`. Start it from a session with Accessibility and Input Monitoring access.

- **AN-01 Rapid retarget and restore.** On a disposable resizable document window, trigger left-half then right-half while it is still moving. Verify the window settles at right-half and stays there. Trigger restore and compare with the original frame.
- **AN-02 Mouse-down cancellation.** Trigger left-half and press and hold the mouse button on the title bar while the window is moving. Verify the frame stops changing while held. Repeat as needed to catch the motion, then release and restore the window.
- **AN-03 Constrained settlement.** Repeat on a resizable window whose minimum width exceeds half of the test display. Record the achieved frame after the first action, then run right-half and restore. Verify restore returns to the original frame after the constrained action and the follow-up action.

Record each result using the fields above. AN-01 and AN-03 passed on 2026-11-23 (below); AN-02 is pending. Case 5 of the automated suite covers the animated left-half move and animated restore (41 samples, 2 distinct intermediate frames, requested 0,30,1280,1329 observed 0,31,1280,1327, and restore to 100,130,500,400 exactly).

AN-01 and AN-03 are automated by case 10 of the suite, on windows the script creates: AN-01 on a resizable helper window (rapid left-half then right-half, one-second stay check, restore) and AN-03 on a helper window whose minimum width is 60% of the visible width (left-half, right-half, restore). Recorded on 2026-11-23, `09471b9` + case 10 (uncommitted), macOS 27.2.1 (26B131), one 2560x1440 display with visible frame 0,30 2560x1329, results file `native-smoke-20261123-091138.md`:

| Case | Status | Observed |
| --- | --- | --- |
| AN-01 | PASS | Helper window 1130,305 300x232. URL `left-half` then `right-half` with no wait settled at 1280,30 1280x1328 (requested 1280,30 1280x1329), 20 samples over 1 s stayed there, and URL `restore` returned 1130,305 300x232 exactly. |
| AN-03 | PASS | Helper window with a 1536x400 minimum (60% of the width) at 512,255 1536x432. `left-half` (requested 0,30 1280x1329) settled at 0,30 1536x1328, docked left; `right-half` (requested 1280,30 1280x1329) settled at 1024,30 1536x1328, docked right; `restore` returned 512,255 1536x432 exactly. |
| AN-02 | PENDING | Mouse-down cancellation needs a real held mouse button, so it stays manual. |
 AN-02 (mouse-down cancellation) stays manual, because it needs a real mouse button held on a moving title bar.

## Opt-in native smoke suite

`scripts/native_smoke.sh` automates the safe subset of the cases above, and the focused-window cases it covers. It is opt-in: it refuses to run unless `GOWINDOWMANAGER_NATIVE_SMOKE=1` is set, and it is never run by CI or by `go test`. It does not change any setting and never touches another app's windows, except case 4 under `--include-apps`.

```sh
GOWINDOWMANAGER_NATIVE_SMOKE=1 scripts/native_smoke.sh [--out DIR] [--binary PATH] [--include-apps] [--only N[,N...]]
```

- `--only N[,N...]` runs only the listed cases, for example `--only 9,16`. Cases 2, 3 and 6 share one listener and run together when any of them is listed. A run with `--only` is a partial run and does not replace a full run for a release.
- `--out DIR` sets the results directory (default `./native-smoke-results/`, which is gitignored).
- `--binary PATH` tests an existing binary. Without it, the script builds `gowindowmanager` from this checkout into its temp directory, so the repository's binary is not overwritten.
- `--include-apps` also runs case 4 against Calculator, but only when Calculator is already running. The script never launches other apps. This is the one exception to the rule that other apps' windows are not touched, which is why it needs its own flag.

**Run it from the terminal that has Accessibility access.** macOS keys the grant to the process that launches the script, and the listener and the one-shot commands run as children of it. The first run may ask for Automation permission for System Events and TextEdit. The script only reads these preference keys: `com.apple.HIToolbox` and `TextEdit`'s `Info.plist`.

### Test a Go installation

Use a temporary install directory to test the versioned module without replacing your normal executable. Set `GOPRIVATE=github.com/amammay/gowindowmanager` and authenticate Git while the repository is private.

```sh
install_dir="$(mktemp -d)"
revision="$(git rev-parse HEAD)"
GOBIN="$install_dir" CGO_ENABLED=1 go install "github.com/amammay/gowindowmanager@$revision"
"$install_dir/gowindowmanager" version
GOWINDOWMANAGER_NATIVE_SMOKE=1 scripts/native_smoke.sh --binary "$install_dir/gowindowmanager"
```

Run from a checkout of the revision under test so the report's checkout and binary versions identify the same source. Cases 2, 3 and 6 share a menu-bar listener, which exercises AppKit and listener startup from the installed binary.

For an in-place upgrade check, create a login-item plist with a temporary `HOME` using the older binary, then install the newer revision into the same `GOBIN`. Compare the plist before and after, confirm `ProgramArguments[0]` still resolves to the installed binary, and run its `version` and `login-item status` with the temporary `HOME`. This checks path continuity. Permission persistence and launchd startup at login need a separate check in a disposable user session.

### Safety rules (enforced in the script)

- It creates its own TextEdit documents with `make new document`, identifies each by its document `id`, and records the CoreGraphics window number of each new window. It acts only on those documents and closes them without saving on exit.
- Case 7 moves a neighbour window, so before it runs the script lists the on-screen layer-0 windows on the primary display. It runs only when every such window belongs to a document the script created. Otherwise the case is SKIP and names the other windows. Terminal windows on the same display therefore cause a SKIP.
- Cases 9, 10, 12, 13, 14, 16 and 17 run helper processes that create their own windows. They run gowindowmanager only while that helper is frontmost, check again just before each command, and kill the helper at the end of each sub-case and on exit.
- Case 11 briefly holds Control+Option+Left in a helper process (`rg-smoke-helper hotkey`), which is the exclusive Carbon owner for that combination. The listener it starts binds only F20 and the conflicting Left, and the Left registration is expected to fail. The helper and every listener are stopped on exit, and the temporary configs are removed.
- Focused-window cases check, before each key press or one-shot command, that TextEdit is frontmost and the test window is the focused window.
- The listener runs from a temporary config in a temporary directory, with `HOME` set to a temporary directory. Its single-instance lock is therefore private to the run, and the script checks that the lock is released after the listener exits.
- It does not change system settings, does not register LaunchServices, does not install a login item (`launchOnLogin` is never set), and does not touch the privacy database.
- Case 15 runs an opt-in cgo test (`panels_native_darwin_test.go`, `GOWINDOWMANAGER_NATIVE_PANELS=1`) as its own process with the private `HOME`. It shows only that process's own non-activating panels, through test-only hooks in `native_panels_darwin.m` (`rg_panel_probe`, `rg_own_windows`, `rg_test_spin`) that read state and change nothing. It never touches another app's window, synthesizes no input, and fakes Reduce Motion and Reduce Transparency in the footprint's presentation input instead of changing the system settings. It reads the frontmost pid before and after each sub-case, and the script reads it again around the whole test; a change fails the case.
- Synthetic drags do not move windows on macOS, so drag snapping and the stack badge's hover over a real stack are not automated. Case 15 covers the panels they show.

### Cases

| Case | Scenario | Expectation (within 2 points, primary visible frame) |
| --- | --- | --- |
| 1 | One-shot `left-half`, `right-half`, `maximize`, `top-left`, `center` | Halves, full, top-left quarter, and the start size centered. Starts from 500 x 400 at (100, 100) inside the visible frame. |
| 2 | Listener Left x3 with `subsequentExecutionMode: resize`, then Return; Right on a fresh window | Widths 1/2, 2/3, 1/3, then full; Right gives the right half. |
| 3 | Listener Left, then `restore` on Control+Option+Delete | Returns to the start frame. |
| 4 | `maximize` on Calculator (`--include-apps`, Calculator running) | Exact maximize, or a constrained-placement error. The Calculator window is left moved and must be restored by hand. |
| 5 | `experimentalWindowAnimations` with a left-half move | At least two distinct intermediate frames sampled every 30 ms for up to 4 s, the exact final frame, and an animated restore. |
| 6 | GetURL Apple events sent to the listener pid: `execute-action?name=left-half`, then `restore` | Same frames as cases 1 and 3. The event is sent directly to the pid, with no LaunchServices involvement. |
| 7 | Two script-created windows side by side, repeated Left with `cooperativeCornerResize: true` | The left window takes 1/2, 2/3, then 1/3 and the neighbour takes the complement each time. Guarded as above. |
| 8 | A second `listen` while the first holds the lock | The second process exits 0 and prints `asked the running listener (pid N)`. The holder logs the relaunch route, the lock file names the holder, and the lock is free after the holder exits. The `another gowindowmanager listener is already running (pid N)` error is printed only if the signal cannot be sent, so it is not the expected result here. |
| 9 | `fixed` 640x420 window: `maximize`; `minsize` window (at least 1700x900, or 75% of the display width when half the display is at least 1700 wide): `left-half` | The helper window is created by the script, so no `--include-apps` is needed. The fixed window keeps 640x420 inside the visible frame. The minimum-size window keeps at least its minimum size, and the CLI either exits 0 or reports a constrained placement. Each command runs only while the helper is frontmost, and the helper is killed afterwards. Marked BLOCKED if the helper never becomes frontmost. |
| 10 | AN-01 and AN-03 on script-created windows, with one animation listener (the case 5 config). 10a: a `minsize` 300x200 window gets `left-half` then `right-half` with no wait, settles at right-half, stays there for 1 s, then `restore`. 10b: a `minsize` window 60% of the visible width by 400 gets `left-half`, then `right-half`, then `restore`. | 10a: the window settles within 2 points of right-half and every sample over the following second stays there, then restore returns to the original frame. 10b: after left-half the width is at least its minimum and the left edge is within 2 points of the visible left edge; after right-half the width is at least its minimum and the right edge is within 2 points of the visible right edge; restore returns to the original frame. Each URL is sent only while the helper is frontmost (checked right before each one), and the helper is stopped at the end of each sub-case. A sub-case is BLOCKED when the helper is not frontmost. |
| 11 | HK-01 with a helper process as the exclusive owner of Control+Option+Left (`rg-smoke-helper hotkey 123 6144`, which prints `ready` once registered). A listener with the legacy config (F20 with Control+Option+Shift+Command as shortcut 1, Left with Control+Option as shortcut 2) runs with a private HOME and no `--menu-bar`. Then the helper is stopped, and a listener with the F20 binding only is started. | The legacy listener exits non-zero within 5 s, and its log has `could not register shortcut 2 (OSStatus N)` and `no shortcuts were kept registered`. The helper's `ready` line appears within 3 s. The F20-only listener starts, is still running about 1 s later, and logs no `could not register` line. A failure to register shortcut 1 is BLOCKED, because the first binding is then unavailable on this machine. If the legacy listener is still running after 5 s, the conflict was not detected, and the case is FAIL. Each listener is stopped with SIGTERM after the check. Conflicts that are not reported by macOS are recorded as they happen, not as passes. |
| 12 | `tile-active-app` and `cascade-active-app` on a helper (`rg-smoke-helper multi 3 X Y W H panel`) with three windows at one frame, the last a floating utility panel. 12a: tile. 12b: a fresh helper, cascade. | 12a: a 2 x 2 grid (columns = ceil(sqrt n), rows = ceil(n / columns), cells of visible / (columns, rows), filled row-major) in the helper's Accessibility window order, each value within 1 point. 12b: windows 30 points apart from the visible top-left, all with the first window's size, the first Accessibility window rotated to the last step, and the helper still frontmost afterwards. |
| 13 | `cycle-stacked-windows`, `cycle-stacked-windows`, `cycle-stacked-windows-backward` on three helper windows at an unusual frame (visible origin + 137, 211; 531 x 377). | Before each run the script reads the helper's front-to-back order and its Accessibility-focused window, and expects upstream's ring rule: from the stack [A, B, C] with A focused, forward raises C and backward raises B. Each one-shot starts a fresh ring. SKIP when any other process has a layer-0 window whose origin is within 20 points of the test origin, since it would join the stack. |
| 14 | One-shot calculations on one helper window, reset to its start frame before each: `first-third`, `center-third`, `last-third`, `first-two-thirds`, `top-vertical-third`, `middle-center-ninth`, `bottom-left-ninth`, `almost-maximize`, `maximize`, `center-prominently`. | Frames computed in the script from the primary visible frame with upstream's formulas (floored thirds and ninths stacked from the bottom, rounded centering, `center-prominently` raised by a quarter of the spare height), each value within 1 point, which covers the one point macOS trims from a full-height window. |
| 15 | The drag-snap footprint, the minimum window size notice and the stack badge list, each shown by the panel test's own process (sub-cases `FootprintFlatFade`, `FootprintFadeSkipped`, `FootprintBlurAppearance`, `SizeWarningNotice`, `StackBadgeList`). | See [Native panel cases](#native-panel-cases). The window server lists only the panel under test for this pid, at the expected frame and level; each panel is non-activating, never key or main, and leaves the process inactive; the footprint and the notice ignore the mouse, while the list takes row clicks by design; each hides on time; and the frontmost pid is unchanged. |
| 16 | `moveFixedSizeToEdge` on one `fixed` 640x420 helper window: one-shot `left-half`, `right-half`, `top-right` and `bottom-left` with mode 1 (edgesAndCorners), `top-left` and `left-half` with 2 (corners), `top-right` with 3 (centered), and `bottom-left` and `right-half` with 4 (leadingCorner), each with a temporary `--config`. | The window keeps its size, and its origin is computed in the script from upstream's `ClampedWindowAligner` in Accessibility coordinates, each value within 1 point: edge-aligned on an axis whose target shares one visible-frame edge, centred (offset rounded from the zone's top or left) when it shares both or neither, corners mode aligning only for a corner target, centered never, and leadingCorner at the zone's top-left. AppKit reports the helper's size as settable, so the standard write runs and the realignment (upstream `EdgeAlignmentWindowMover`) places it, and an exit 5 is accepted only with a constrained-placement report, as in case 9. |
| 17 | `cyclingOverlapOffset` with two helper processes: A takes `bottom-left` and stays as the obstacle; B then takes `bottom-left` with a temporary `--config` that turns the offset off, and again with one that turns it on. SKIP when another process has a layer-0 window within 20 points of the quarter's top-left corner. | Off: B lands on A's frame. On: B keeps A's size and moves 11 points right and 11 up (one `cyclingOverlapOffsetSize` step, which upstream takes up and right in AppKit space when the quarter has room above it), each value within 1 point. A does not move. |

Case 8 runs its listener without `--config`. With a config and no menu bar, the relaunch would open the config file in the default application, which would open a window the script did not create.

### Native panel cases

Case 15 shows each panel through the same Go entry points the listener uses (`darwinFootprint`, `darwinSizeWarning`, `darwinStackBadge`), with presentations from `footprintPresentationFor`, and checks it with `CGWindowListCopyWindowInfo` filtered to the test's pid and with the panel's AppKit state. The footprint's fade animates the content layer's opacity, so the window server's window alpha stays 1, and the fade is sampled from the presentation layer every 8 ms; the size notice keeps AppKit's default ordering animation, as upstream's `WindowSizeWarning` does, so its window alpha is sampled from the window list every 10 ms. Run it on its own with:

```sh
GOWINDOWMANAGER_NATIVE_PANELS=1 go test -run '^TestNativePanels$' -count=1 -v .
```

Recorded on 2026-11-25 in the full suite run, `fd99edc` + case 15 (uncommitted), macOS 27.2.1 (26B131), one 2560x1440 display with visible frame 0,30 2560x1329, results file `native-smoke-20261125-091331.md`; the frontmost pid was unchanged across every sub-case and around the whole test:

| Sub-case | Status | Observed |
| --- | --- | --- |
| FootprintFlatFade | PASS | Default settings (flat, alpha 0.3, fade on). Window server bounds 200,180 400x300 for the zone 200,180 400x300, layer 8 (`NSModalPanelWindowLevel`), window alpha 1, ignores the mouse, not key or main, process inactive, border 2 and an opaque fill. The content opacity rose through 12 intermediate samples, from 0.027 at 41 ms to 0.278 at 142 ms, and reached 0.3 at 151 ms; after the hide it fell from 0.269 at 9 ms to 0.027 at 84 ms, and the panel left the window list by 102 ms. |
| FootprintFadeSkipped | PASS | With `footprintFade` false, with Reduce Motion faked, and with blur and Reduce Transparency faked, the presentation had no fade (and no blur in the last), the opacity was 0.3 at the first probe (under 5 ms) and in every sample over 60 ms, and the hide returned in under 1 ms with the panel already out of the window list. |
| FootprintBlurAppearance | PASS | `footprintBlur` with `footprintAlpha` 0.25: the full-screen UI material (15) and the shadow shown, window bounds 104,84 592x492 (the zone padded by 96 points), layer 8, border 1. `blurAppearance` 2 gave a dark appearance with a black fill at 0.25; 1 gave light with a white fill at 0.25. Each faded to opacity 1 by 130 to 135 ms through 10 or more intermediate samples, and left the window list about 100 ms after the hide. Held below the test's own size notice, the footprint moved to layer 3 behind it with the shadow hidden, and the next hide removed it at once. |
| SizeWarningNotice | PASS | Bounds 1142,1279 275x48: 48 high, 32 points above the visible bottom (1279 + 48 = 1359 - 32), centered on x 1280, layer 3, ignores the mouse, cannot become key, process inactive. Shown again 1.5 s after the first show, it was ordered out 3.006 s after the newer show and its window alpha fell from 0.921 to 0 before it left the window list at 3.259 s. `rg_size_warning_hide` at 300 ms ordered it out at once, and it left the list 256 ms later; the cancelled dismissal brought nothing back. |
| StackBadgeList | PASS | Three rows of the test process at `stackBadgeListFrame` (120,150 260x74): window server bounds 120,150 260x74, layer 3 (`NSFloatingWindowLevel`), window alpha 1, three row views, not key after the show although it can become key, process inactive, mouse events accepted for row clicks, no queued event, and gone from the window list right after the hide. |

### Recorded runs

| Date | Commit / macOS build | Passed | Skipped | Results file |
| --- | --- | --- | --- | --- |
| 2026-11-20 | `7a3f3ed` / 27.2.1 (26B131) | 1 (five placements), 2, 3, 5, 6, 8 | 4 (needs `--include-apps`), 7 (other windows on the primary display) | `native-smoke-20261120-084151.md` |
| 2026-11-20 | `629c3ad` + Dock correction (uncommitted) / 27.2.1 (26B131) | the same cases, with every requested and observed frame unchanged | the same two | `native-smoke-20261120-085358.md` |
| 2026-11-23 | `13c6793` + smoke case 9 (uncommitted) / 27.2.1 (26B131) | 1–3, 5, 6, 8 in every run; 9a in `native-smoke-20261123-084913.md`, 9b in `native-smoke-20261123-084723.md` | 4, 7 as before; 9b BLOCKED in the later run (focus taken by another app before the command) | `native-smoke-20261123-084913.md` |
| 2026-11-23 | `09471b9` + case 10 (uncommitted) / 27.2.1 (26B131) | 1 (five placements), 2, 3, 5, 6, 8, 9 (9a and 9b in one run), 10 (AN-01, AN-03) | 4, 7 as before | `native-smoke-20261123-091138.md` |
| 2026-11-23 | `55e1d1b` + case 11 (uncommitted) / 27.2.1 (26B131) | 1 (five placements), 2, 3, 5, 6, 8, 9, 10, 11 | 4, 7 as before | `native-smoke-20261123-102437.md` |
| 2026-11-24 | `2f2910d` + cases 12 to 14 (uncommitted) / 27.2.1 (26B131) | 1 (five placements), 2, 3, 5, 6, 8, 9, 10, 11, 12, 13, 14 | 4, 7 as before | `native-smoke-20261124-090807.md` |
| 2026-11-25 | `fd99edc` + case 15 (uncommitted) / 27.2.1 (26B131) | 1 (five placements), 2, 3, 5, 6, 8, 9, 10, 11, 12, 13, 14, 15 (five panel sub-cases) | 4, 7 as before | `native-smoke-20261125-091331.md` |
| 2026-11-25 | `92d8014` + case 16 (uncommitted) / 27.2.1 (26B131) | 16 (nine placements), run alone with `--only 16` | none | `native-smoke-20261125-115239.md` |
| 2026-11-25 | `92d8014` + case 17 (uncommitted) / 27.2.1 (26B131) | 17 (offset off and on), run alone with `--only 17` | none | `native-smoke-20261125-115453.md` |

Details from the first recorded run (`native-smoke-20261120-084151.md`): case 2 repeated Left to widths 1280, 1706.67 and 853.33 before Return maximized; case 3 restored 100,130,500,400 exactly; case 5 sampled 41 frames with 2 distinct intermediate frames and settled at 0,31,1280,1327 with an exact restore; case 6 delivered both URL actions to the listener pid; case 8 had the second `listen` exit 0 with `asked the running listener (pid N)`, the lock naming the holder, and the lock released after the holder exited.

Case 16 on its own (visible frame 0,30 2560x1329, helper frame 640x452 with its title bar): mode 1 gave 0,469 for `left-half`, 1920,469 for `right-half`, 1920,30 for `top-right` and 0,907 for `bottom-left`; mode 2 gave 0,30 for `top-left` (exit 5, already aligned after the first write) and 320,469 for `left-half`; mode 3 gave 1600,136 for `top-right`; mode 4 gave 0,695 for `bottom-left` and 1280,30 for `right-half` (exit 5). The size never changed.

Case 17 on its own: A took bottom-left at 0,695 1280x664; B landed on 0,695 with the offset off and on 11,684 with it on; A stayed at 0,695.

### Results file

Each run writes `native-smoke-<timestamp>.md` into the output directory, in the record format at the top of this document: environment fields, a status table (PASS, FAIL, SKIP, BLOCKED per case), per-case details with the requested and observed frames and the CLI output, and a list of the manual cases marked MANUAL or PENDING. The script exits 1 when any case is FAIL or BLOCKED.

Attach the results file to the release checklist for each release candidate, and note the commit and macOS build it records. A SKIP or a MANUAL row is not a pass. Keep the manual matrix above for the cases the script does not cover.

## Settings window shortcut recorders

`TestSettingsWindowRecorder` types chords into the recorders of the real settings window. It is opt-in, shows a window, and is not run by CI:

```
GOWINDOWMANAGER_NATIVE_RECORDER=1 go test -count=1 -run TestSettingsWindowRecorder -v .
```

It builds the key, modifier and mouse events in the test process and hands them to the window object (`performKeyEquivalent:` for Control and Command chords, then `sendEvent:`). Nothing is posted to the system, no global shortcut is registered, HOME and the configuration are temporary, and the window is ordered behind other windows without activating the test binary. Each recorded chord goes through the window's change queue, the controller and the configuration file, and the row is read back. It covers:

- chords with Control, Option, Shift and Command, including Command-W, Control-Tab, and Control with Delete or Escape, and that other modifier flags are dropped;
- Escape cancelling, and Delete and Forward Delete clearing, on the Shortcuts and Behavior tabs;
- a modifier pressed on its own, which is shown while held and records nothing;
- a chord used by another action or a Todo binding, and one with no modifier: the file keeps its contents and the row shows why;
- Space and Return starting a recording, and their auto-repeat;
- recording ending on a second click, a click on another recorder or on the window background, the resign-key notification, and close.

Not covered: real keyboard hardware and input sources, chords that macOS or another app takes before the window sees them, the suspension of registered global shortcuts while recording (none are registered here), mouse-button recording (not implemented), and a click that ends a recording by landing on another kind of control.

| Date | Commit / macOS build | Result |
| --- | --- | --- |
| 2026-11-25 | `fd99edc` + recorder test and fixes (uncommitted) / 27.2.1 (26B131) | PASS. The first run found two defects, fixed here: the auto-repeat of the Space or Return that started a recording was recorded (and refused), and a click on the window background left the recorder recording, so the next key there was recorded. |

## Welcome window

`TestNativeWelcome` opens the real first-launch welcome window four times through `runWelcomeOnboarding`, with a temporary `--config` and a private `HOME`. It is opt-in and is not run by CI:

```sh
GOWINDOWMANAGER_NATIVE_WELCOME=1 go test -count=1 -run '^TestNativeWelcome$' -v .
```

Inside the modal loop a test-only hook (`rg_welcome_test_arm`) records the window's AppKit and window-server state, then ends it as a user would: `performClick:` on Recommended, on Spectacle, a Return key event handed to the window object, or `performClose:`. Nothing is posted to the system. It checks the localized heading and button titles, that the window is modal, key and at the modal panel level (8) with the process active, as upstream's `NSApp.runModal(for:)` makes it, that it is titled and closable with its title hidden and its titlebar transparent, 380 points wide and centred horizontally on the main screen, that Recommended alone is the default button and has the menu bar symbol, that the window leaves the window list afterwards, and that the file then holds `wasWelcomeDisplayed` with the chosen preset and mode (Recommended, Return and close: `rectangle-recommended` and `across-monitor`; Spectacle: `spectacle` and `resize`). The window activates the test binary, as upstream's does, so focus leaves the frontmost application while it runs; focus moving elsewhere mid-case fails that case.

Not covered: the launch that triggers it, which needs `listen --menu-bar` to wait for an Accessibility grant, so it needs a user granting access in System Settings.

| Date | Commit / macOS build | Result |
| --- | --- | --- |
| 2026-11-25 | `92d8014` + welcome test (uncommitted) / 27.2.1 (26B131) | PASS in two consecutive runs (window 380x323 at 1090,282 on a 2560x1440 screen, layer 8). An earlier run failed only the close case, with the window no longer key and the process inactive: focus had moved to another application during the case. |

## Relaunch route

`TestNativeRelaunch` runs the relaunch handler that a second launch signals against the test process's own status item and settings window. It is opt-in and is not run by CI:

```sh
GOWINDOWMANAGER_NATIVE_RELAUNCH=1 go test -count=1 -run '^TestNativeRelaunch$' -v .
```

With `relaunchOpensMenu` on, the handler opens the status menu through the same `performClick:` on the test's own status button that the listener uses; a test-only hook (`rg_status_test_arm`) records the menu while it tracks and then cancels the tracking in the process, as a click elsewhere would. With `hideMenubarIcon` on too, the item is added for that one click and removed afterwards, as upstream's `openMenu` does. With `relaunchOpensMenu` off, the settings window opens, also while the icon is hidden. Nothing is posted to the system, the controller has no login item, and the configuration and `HOME` are temporary. The status item shows in the menu bar for a few seconds.

The status button's own window is not in the window list under the test's pid on this macOS, so its position is read from AppKit. With the icon hidden, the menu opens at the left of the screen (x -80 in the run below), since the item is clicked before the menu bar has placed it; upstream's `openMenu` adds and clicks the item the same way.

| Date | Commit / macOS build | Result |
| --- | --- | --- |
| 2026-11-25 | `92d8014` + relaunch test (uncommitted) / 27.2.1 (26B131) | PASS. The menu tracked with 29 shown items, one menu window under the status button at 1888,0 36x30, and the process stayed inactive; the hidden icon was removed again after the click; the settings window opened as the one normal-level window, 492x696, in both icon states. |

## Native memory soak

`TestNativeSoak` repeats the native paths that need no other application's window, so that a leak in the manually reference-counted `native_*darwin.m` files shows up under the macOS `leaks` tool and as memory growth. It is opt-in and is not run by CI. Each of these paths runs 300 times per round, for four rounds:

| Path | What one iteration does |
| --- | --- |
| StatusMenu | `SetMenu` with the full menu (with and without all actions and additional sizes), the unauthorized menu, or titles and key equivalents that are not valid UTF-8; then `presentMenu` applied to the root menu and to a submenu, as their opening does, and the closing's clear. A test hook (`rg_status_test_present`) passes the focused window and frontmost application in, instead of reading another process through Accessibility, and nothing is shown. |
| StatusItemRestart | `Stop` and `Start` of this process's status item, and a new menu. |
| SettingsWindow | `Show` ordered behind the other windows without activation (the recorder test's quiet mode), `Update` in place with changed settings, a full tab rebuild every tenth iteration (the model without a config file adds the notice), two queued changes taken with `Take` (one not valid UTF-8), and `Close` every tenth iteration. |
| Footprint | `Show` without the fade, flat and blurred, dark and light, sometimes twice; `Hide`; `Close` and re-creation every tenth iteration. |
| SizeWarning | `Show` with the localized title or text that is not valid UTF-8, then `Hide`. |
| StackBadge | `Show` with one to five rows of this process (a title that is not valid UTF-8 every sixth), `Select`, drain `Take`, `Hide`. |
| Text | `localizedStandardCompare` with valid and invalid UTF-8, and `preferredLanguages`. |
| Displays | `displays`, `dockInfo`, `screensHaveSeparateSpaces`, `cursorLocation`, the Reduce Motion and footprint accessibility reads. |
| WindowList | `CGWindowListCopyWindowInfo` reads: `listWindowRecords`, `visibleSpaceRecords`, `ownOnscreenWindows` and `windowServerFrame` of this process's footprint. All read-only. |
| OwnAccessibility | Accessibility reads of this process only, with its footprint panel shown (no fade) so that it has a window: its windows, each window's frame, traits and animation reads (position, size, geometry, full screen, minimum size; each handle closed), bundle identifier, launch time and a stack badge title. |

Every window that appears is this process's own: the status item, the settings window (ordered back, never key), and the non-activating panels. No other process's window is read through Accessibility, moved, raised or activated; no input is posted; no setting, configuration file or login item is written. After every path the test fails when this process is frontmost or active, or still lists an on-screen window. The soak takes about six minutes, and the user may move focus meanwhile, so a frontmost pid that changes to another application is logged rather than failed. It also fails when the physical footprint grows by more than 8 MB from the end of round 1, by which time AppKit's caches are warm, to the end of round 4.

Run it with a temporary `HOME`, from the terminal that has Accessibility access (the frontmost read uses it), first under `leaks`:

```sh
go test -c -o /tmp/soak.test .
mkdir -p /tmp/soak-home
HOME=/tmp/soak-home GOWINDOWMANAGER_NATIVE_SOAK=1 MallocStackLogging=1 leaks --atExit -- /tmp/soak.test -test.run '^TestNativeSoak$' -test.v
```

and then without `MallocStackLogging`, whose stack records count toward the footprint, for the memory numbers:

```sh
HOME=/tmp/soak-home GOWINDOWMANAGER_NATIVE_SOAK=1 /tmp/soak.test -test.run '^TestNativeSoak$' -test.v
```

`GOWINDOWMANAGER_NATIVE_SOAK_ITERATIONS=N` changes the iterations per path and round, `GOWINDOWMANAGER_NATIVE_SOAK_PATHS=SettingsWindow,Footprint` runs a subset, and `GOWINDOWMANAGER_NATIVE_SOAK_HOLD=30s` keeps the process alive at the end so `heap <pid>` or `vmmap <pid>` can inspect it. `leaks` exits 1 when it reports any leak, including the noise below.

### Findings

- **Fixed: Accessibility values leaked on a failed read.** The first run under `leaks` reported eight `AXUIElement` root leaks allocated in `copyFocusedApplication` under `rg_frontmost_pid`, one for each frontmost read that failed while focus was moving between applications. `AXUIElementCopyAttributeValue` can write a retained value and still return an error, and the shared `readValue` helper returned false without releasing it. It now releases the value and clears it on any failure. All 29 callers of `readValue` benefit, including the listener's focused-window and frontmost reads. After the fix, a run that again had a failed frontmost read reported no `AXUIElement` leak.
- **Fixed: the remaining direct Accessibility copies leaked on a failed read.** Every attribute copy now goes through `rgCopyAttribute` in `native_darwin.m` (declared `CF_RETURNS_RETAINED`, so `clang --analyze` checks its callers), which releases a value that a failed copy wrote. Before, `rg_dock_info`, `rgCopyAXValue` (the animation's position and size reads), `rg_window_fullscreen_read` and `rg_focused_open` returned without releasing it. The case is rare in normal use, so it was confirmed by fault injection: a test-only `DYLD_INSERT_LIBRARIES` dylib that interposes `AXUIElementCopyAttributeValue` and reports every other successful copy of the frame, role, children, window-list and full-screen attributes as `kAXErrorCannotComplete` while still returning the value. With `GOWINDOWMANAGER_NATIVE_SOAK_PATHS=OwnAccessibility,Displays`, 100 iterations and `leaks <pid>` during `GOWINDOWMANAGER_NATIVE_SOAK_HOLD` (`leaks --atExit` drops `DYLD_*` variables), the old code leaked 202 Dock children arrays from `rg_dock_info` and 100 `AXValue`s each from `rg_window_position_read` and `rg_window_size_read` (1,009 leaks in all); the fixed code reports only the noise below. `rg_focused_open` reads another application's focused window, so it was not soaked; it shares the helper.
- **Fixed: the size notice's content view was over-retained.** `sizeWarningCreate` never released the `NSVisualEffectView` it set as the panel's content view, and the fallback `NSImage` used when the symbol is missing was never released. Both are created once per process, so `leaks` does not report them (the panel still references them), but they would outlive a released panel.
- **Bounded, not a leak: the settings window's first build.** The first `Show` adds about 170 MB of resident memory and 1.1 million live malloc nodes, most of them SwiftUI and AttributeGraph objects and `NSKeyValueDependency` records that AppKit creates for the toolbar-style `NSTabViewController` on this macOS. `heap` shows the same totals after 1 build (118 MB, 41,025 `NSKeyValueDependency`) and after 24 rebuilds and 240 in-place updates (120 MB, 41,036), and the same 146 `RGSettingsRecorder` objects, so rebuilds release their old views. Rounds 2 to 4 of the path add under 1 MB each.
- **Transient: the size notice.** 300 shows and hides add about 5 MB of resident memory within a round (AppKit's ordering animation and the pending three-second dismissals). The next path returns to the same level, and the level is the same from round to round.

### System-framework noise

One leak remains in every run and is not this repository's code: **one 48-byte `xpc_date_t`** allocated by `xpc_date_create_from_current` under `runtime.osinit_hack_trampoline`, the Go runtime's start-up workaround on macOS. It happens once per process, before any test code runs.

### Results

| Date | Commit / macOS build | Result |
| --- | --- | --- |
| 2026-11-27 | `2db029c` + soak test (uncommitted, before the fixes) / 27.2.1 (26B131) | 100 iterations per path and round under `leaks`: 9 leaks for 560 bytes, the eight `AXUIElement` leaks from `rg_frontmost_pid` and the Go runtime's `xpc_date_t`. |
| 2026-11-27 | `2db029c` + soak test and fixes (uncommitted) / 27.2.1 (26B131) | 300 iterations per path and round under `leaks`: PASS, **1 leak for 48 bytes** (the Go runtime's `xpc_date_t`). 1,164,790 nodes for 138,596 KB live at exit. With `MallocStackLogging`, resident memory after rounds 1 to 4 was 459.8, 464.6, 465.8 and 467.2 MB and the footprint was 356.4, 280.5, 281.5 and 282.9 MB. Focus moved to other applications during the run (logged), and this process never became frontmost or active. |
| 2026-11-27 | `2db029c` + soak test and fixes (uncommitted) / 27.2.1 (26B131) | 300 iterations per path and round, without `MallocStackLogging`: PASS. Resident memory after rounds 1 to 4 was 355.8, 361.2, 362.9 and 364.5 MB (growth of 5.4, 1.7 and 1.6 MB per round of 3,000 calls, slowing down; resident memory also counts shared framework pages as they are touched), and the physical footprint was 210.1, 190.0, 184.9 and 183.9 MB, so the footprint did not grow. Each round took about 62 s, most of it the settings window. |

## Idle listener cost

An idle `listen --menu-bar` should cost almost nothing. The listener loop waits for a shortcut and then runs every source's `Poll`. Since 2026-12-01 it no longer polls every 100 ms (`e5e26c2` waits up to 1 s, and the follow-up up to a minute): each native source calls `rg_listener_wake` when it queues something (a tap event, a click, a notification, a URL), which posts one coalesced event to the AppKit or Carbon pump, and the SIGHUP, SIGUSR1 and quit signals wake it the same way. A controller with timed work reports it through its `NextDeadline` (`listener_deadlines.go`), so the loop keeps its 100 ms pace only while such work is pending, such as the stack badge, the new-window action, a Todo display sample or an Enhanced UI read after an activation. The list below shows what each poll does while idle.
- `stackBadge`, the new-window action, the title bar, the green button, the mouse buttons, drag snapping and the window animator each return at once while their feature is off. The animator shortens the wait only during a motion.
- The menu bar sync and the relaunch and reload checks are Go-only.
- The workspace activation observer is notification-driven, with one Accessibility read a minute as its safety net (one a second when the observer cannot be installed).
- The Enhanced UI activation policy reads the frontmost application only for 250 ms after the observer reports a change.
- The trust monitor samples `AXIsProcessTrusted` when the system posts `com.apple.accessibility.api` (then every 300 ms for 3 s, since the trust answer can trail the notification) and once a minute as a safety net; upstream does not sample it at all once it runs.
- The Todo display poll samples the layout every 250 ms, but only while Todo mode is on with a Todo application set.

`enhanced_ui_test.go`, `todo_display_reflow_test.go`, `app_activation_test.go` and `accessibility_monitor_test.go` prove with fakes that these polls make no native call while their feature is off or nothing happens.

The procedure below measures a listener that cannot move a window. It uses a temporary `HOME`, a config whose only shortcut is Control+Option+Shift+Command+F20 (which is never pressed), drag snapping off, and no `newWindowAction`, Todo or cooperative settings. The listener idles for 10 s, then `top` samples it over 60 s. `IDLEW` is idle wakeups and `CSW` is context switches, both over the interval, and `ps` gives the CPU time used. `powermetrics` needs root and was not used.

```sh
tmp=$(mktemp -d)
mkdir "$tmp/home"
cat > "$tmp/idle.json" <<'EOF'
{"version":1,"shortcuts":[{"key":"F20","modifiers":["Control","Option","Shift","Command"],"action":"center"}],"windowSnapping":false}
EOF
HOME="$tmp/home" ./gowindowmanager listen --menu-bar --config "$tmp/idle.json" & pid=$!
sleep 10; ps -o cputime= -p $pid
top -l 2 -s 60 -pid $pid -stats pid,cpu,idlew,power,csw | tail -1
ps -o cputime= -p $pid
kill -INT $pid; rm -rf "$tmp"
```

### Results

All rows were measured on one display, with the user's own applications running. Each row is one 60 s interval, and the two builds were run alternately.

| Date | Commit / macOS build | CPU time in 60 s | Idle wakeups | Context switches |
| --- | --- | --- | --- | --- |
| 2026-11-27 | `f8c485f` (before) / 27.2.1 (26B131) | 0.47 s, 0.24 s, 0.25 s (0.4 to 0.8%) | 1425, 0, 3 | 51,903, 52,869, 53,330 (about 880 a second) |
| 2026-11-27 | `f8c485f` + idle polls gated (after) / 27.2.1 (26B131) | 0.10 s, 0.10 s (0.17%) | 1, 0 | 13,013, 15,818 (about 240 a second) |

On 2026-12-01 the comparison was repeated with the default drag snapping on, beside a running Rectangle 0.86, on macOS 27.2 (one 60 s interval each, `top` idle wakeups, `ps` CPU time). The config had eight Control+Option+F13…F20 shortcuts and no other settings. The listener woke about 20 to 30 times a second at 100 ms and about once a second with the wake.

| Date | Build | Drag snapping | CPU time in 60 s | Idle wakeups |
| --- | --- | --- | --- | --- |
| 2026-12-01 | `b53504a` (100 ms poll) | on | 0.45 s, 0.45 s | 1203, 1809 |
| 2026-12-01 | `b53504a` (100 ms poll) | off | 0.22 s | 375 |
| 2026-12-01 | `b53504a` + listener wake | on | 0.10 s | 57 |
| 2026-12-01 | `b53504a` + listener wake | off | 0.08 s | 41 |
| 2026-12-01 | `e5e26c2` + event-driven trust and activation checks, 1 min cap | on | 0.02 s, 0.01 s, 0.00 s | 6, 6, 6 |
| 2026-12-01 | Rectangle 0.86, for reference | on | 0.00 to 0.01 s | 31 to 33 |

The last build was measured over three consecutive quiet minutes with Rectangle running beside it. An earlier pair of minutes, during which the machine was in use (Rectangle's own CPU time rose to 0.03 to 0.04 s and an application activation was logged), measured 0.07 s each, with 6 and 107 wakeups.

`TestNativeListenerWake` (`GOWINDOWMANAGER_NATIVE_WAKE=1`) checks the wake on both pumps: a wake from another goroutine ends a 3 s wait after about 51 ms when sent at 50 ms, a burst of 100 wakes ends one wait only, and a wake after a timed-out wait still works. It also posts `com.apple.accessibility.api` from another process and checks that the notification is counted and wakes the pump (65 ms, including the poster's launch). Whether System Settings posts that notification when this app's own Accessibility switch is turned off or on has not been checked live, since it would revoke the test session's access; the once-a-minute sample covers a missed notification.

The first run of the before build was taken with other activity on the machine, and its numbers are higher than its two later runs. Ablation builds were also measured over 30 s from the same commit, on scratch builds that were not committed. The full poll had 30,691 context switches. Without the Enhanced UI poll it had 15,401, about half the idle cost: that poll made 10 Accessibility focused-application reads a second. Also without the trust and Todo display polls it had 9,072. With no poll at all it had 5,460, and so did a loop that waited 1 s instead of 100 ms. The loop's own wake costs little, and what remains is the 1 s activation fallback read, the 1 s trust sample, and the runtime's and AppKit's own threads.

## Confirmed automated coverage

The fake-backend suite covers constrained and failed writes, successful-history advancement, bounded identity tracking, and cleanup on failures (`history_failure_test.go`, `history_test.go`). Listener and shortcut tests use fakes and verify startup/registration error routing. CI confirms these deterministic code paths only. AX-01 is recorded above from the automated suite's 2026-11-20 run; AX-02 through AX-04 and HK-01 remain pending until their live outcomes are recorded above, and passing fake checks must not be copied into the native result fields.
