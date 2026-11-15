# Native validation runbook

This is an opt-in manual matrix for macOS Accessibility and Carbon behavior. It is deliberately separate from CI: routine tests use fake windows/displays and never move a real window or register a real global shortcut.

**Current status: every live case below is PENDING.** No native case has been run for this baseline. A passing fake-backend test confirms only the simulated behavior, not the macOS Accessibility or Carbon result.

## Record the test environment

Copy these fields into the results for each run:

```text
Run date/time and tester:
Repository commit:
macOS version and build:
Mac model:
Terminal/launcher app and version (the process running rectanglego):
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
go build -o ./rectanglego .
```

For one-shot checks, focus the selected test window immediately before running the command. For Carbon checks, `./rectanglego listen` stays in the foreground until Ctrl-C or SIGTERM. The default listener bindings are Control+Option+Left, Control+Option+Right, and Control+Option+Return. Configuration files used below are temporary and can be removed after the run.

## Native cases

| ID | Status | Scenario | Procedure and expected observation |
| --- | --- | --- | --- |
| AX-01 | PENDING | Resizable app | Focus a normal resizable document window in an app you can safely move. Run `./rectanglego left-half`, then `./rectanglego maximize`. Record each requested and observed frame, CLI output, and whether focus stays where expected. A verified placement should complete without an error and the observed frame should match the requested frame within the implementation's 2-point tolerance. Restore the test window manually. |
| AX-02 | PENDING | Fixed-size or constrained app/window | Focus a known fixed-size window or an app/window with a minimum or maximum size constraint, then run `./rectanglego maximize` or another action that conflicts with that constraint. Record whether the Accessibility call is rejected, whether the app accepts a different frame, and the exact CLI error. If the window is readable but differs from the request, the expected program outcome is a constrained-placement error that includes the actual frame; it must not be reported as a successful exact placement. A one-shot process has no history, so this case does not validate session restore/history. |
| AX-03 | PENDING | Accessibility denied, then re-granted | Use a disposable macOS user or a terminal app whose Accessibility permission can safely be toggled. In System Settings → Privacy & Security → Device Control and Data Access (called Accessibility on earlier macOS versions), turn off access for the app running `rectanglego`. Focus the test window and run `./rectanglego left-half`. Expected: an actionable permission error and no window change. Re-enable access in the same settings pane; restart the terminal app if macOS requires it, then repeat. Expected: the command proceeds to placement. Record the app identity shown in settings and any restart requirement. Avoid broad `tccutil reset` commands. |
| AX-04 | PENDING | Display with a negative origin | In Displays settings, arrange a secondary display to the left of or above the primary display. Put the test window on one display, run `./rectanglego next-display`, and record the layout plus the requested/observed frames. Expected: the window transfers to the next display in the documented top-to-bottom/left-to-right ordering and remains within the selected visible frame where the action permits. Repeat with the secondary display on the other negative-origin axis if available. Restore the original display arrangement and window position afterward. |
| HK-01 | PENDING | Carbon exclusive shortcut conflict and rollback report | Use a disposable user/session and a known shortcut owner such as Rectangle. Arrange for Control+Option+Left to be occupied. Create a temporary legacy config with a low-collision first binding and the known conflict second, then run `./rectanglego listen --config /tmp/rectanglego-conflict.json`. Expected: startup fails at shortcut 2 and reports that no shortcuts were kept registered when Carbon reports rollback success; record any rollback OSStatus error instead. If the first binding itself conflicts, choose another unused combination and repeat. Record whether the conflict is detected at all: macOS or non-exclusive owners may not report every conflict. Do not treat this CLI error alone as proof that a native hotkey can never remain registered after process exit. Stop any test listener with Ctrl-C and remove the temporary file. |

For HK-01, this exact shell setup uses a distinctive first binding followed by the default Left conflict:

```sh
cat > /tmp/rectanglego-conflict.json <<'EOF'
{"shortcuts":[{"key":"F20","modifiers":["Control","Option","Shift","Command"],"action":"left-half"},{"key":"Left","modifiers":["Control","Option"],"action":"right-half"}]}
EOF
./rectanglego listen --config /tmp/rectanglego-conflict.json
rm /tmp/rectanglego-conflict.json
```

For AX-01 through AX-04, record before/after focus and window frames, any Accessibility error text, and whether the app or window disappeared during the operation. If a focused window becomes unreadable or the target app exits, record the exact case and stop repeating it; this runbook does not prescribe recovery of a real app's state.

Record one result row per case; use separate rows for different machines, app versions, or display layouts:

| Case | Status | Date | Commit / macOS build | Observed output, frame, and evidence |
| --- | --- | --- | --- | --- |
| AX-01 | PENDING |  |  |  |
| AX-02 | PENDING |  |  |  |
| AX-03 | PENDING |  |  |  |
| AX-04 | PENDING |  |  |  |
| HK-01 | PENDING |  |  |  |

## Confirmed automated coverage

The fake-backend suite covers constrained and failed writes, successful-history advancement, bounded identity tracking, and cleanup on failures (`history_failure_test.go`, `history_test.go`). Listener and shortcut tests use fakes and verify startup/registration error routing. CI confirms these deterministic code paths only. AX-01 through AX-04 and HK-01 remain pending until their live outcomes are recorded above; passing fake checks must not be copied into the native result fields.
