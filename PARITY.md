# Rectangle parity

[GitHub issue #22](https://github.com/amammay/gowindowmanager/issues/22) is the canonical tracker for parity progress. This file records a reproducible baseline snapshot and current evidence.

## Baseline and scope

The reference is [Rectangle commit `875182d`](https://github.com/rxhanson/Rectangle/tree/875182d), MIT licensed. Its `Rectangle/WindowAction/WindowAction.swift` defines 143 entries in `WindowAction.active`. This CLI lists 132 names: 131 one-shot placements/actions and `restore`, which is available only during a running listener session. Aliases do not count as additional actions.

The map at [`docs/action-parity.tsv`](docs/action-parity.tsv) records every upstream action exactly once as `implemented`, `partial`, or `pending`. Reproduce the count and check its membership against both the pinned source and CLI catalogue:

```sh
git clone --filter=blob:none --no-checkout https://github.com/rxhanson/Rectangle.git /tmp/rectangle-upstream
git -C /tmp/rectangle-upstream checkout 875182d2690e4b8fdf485467b31a3233d630581f
python3 scripts/check_action_parity.py /tmp/rectangle-upstream/Rectangle/WindowAction/WindowAction.swift
```

`implemented` means the named action exists in the CLI and its baseline placement or operation is covered by the current Go implementation and pure/fake tests. It describes the tested Go baseline; macOS behavior and full preference parity require the separate checks below. `partial` means a baseline action exists but behavior is known to differ or remains incomplete. `pending` means the upstream action has no CLI action with that name. Each map row points to evidence below or a canonical follow-up issue.

## Action name map

The 11 pending upstream names are `reverse-all`, `tile-all`, `tile-rows`, `tile-columns`, `cascade-all`, `cascade-active-app`, `tile-active-app`, `left-todo`, `right-todo`, `cycle-stacked-windows`, and `cycle-stacked-windows-backward`. They map to [#11](https://github.com/amammay/gowindowmanager/issues/11) for multi-window operations, [#12](https://github.com/amammay/gowindowmanager/issues/12) for stack cycling, and [#15](https://github.com/amammay/gowindowmanager/issues/15) for Todo actions. These missing names account for the difference between the 143 upstream actions and 132 listed CLI names; the remaining upstream `restore` is session-only. `specified` is `partial` under [#5](https://github.com/amammay/gowindowmanager/issues/5): its gaps and app-constraint handling remain open.

The TSV is the per-action snapshot, including the category/evidence link for each of the 143 names. `scripts/check_action_parity.py` checks that its upstream membership is exact and that all non-pending entries match `rectanglego actions`.

## Preference inventory

[`docs/preference-inventory.tsv`](docs/preference-inventory.tsv) lists every preference declared in upstream `Rectangle/Config/Defaults.swift`, one row per key, with columns `key`, `type`, `upstream_default`, `status`, and `notes`. Statuses mean: `supported` (this CLI has an equivalent setting with the same meaning), `partial` (an equivalent exists but differs, such as a different default), `planned` (not implemented, covered by an open issue linked in the notes), and `unsupported` (intentionally not carried over, with the reason in the notes: internal migration markers and one-time notification state). Reproduce the check with the same clone as the action map, then:

```sh
git clone --filter=blob:none --no-checkout https://github.com/rxhanson/Rectangle.git /tmp/rectangle-upstream
git -C /tmp/rectangle-upstream checkout 875182d2690e4b8fdf485467b31a3233d630581f
python3 scripts/check_preference_inventory.py /tmp/rectangle-upstream/Rectangle/Config/Defaults.swift
```

At the pinned commit the inventory covers 119 declared preferences: 11 supported (`repeatedMaximizeRestoresPrevious`, `specifiedWidth`, `specifiedHeight`, `almostMaximizeWidth`, `almostMaximizeHeight`, `sizeOffset`, `widthStepSize`, `minimumWindowWidth`, `minimumWindowHeight`, `curtainChangeSize` and `smallerShrinksMaximizedHeight`), 1 partial (`subsequentExecutionMode`, whose default is `none` here and `resize` upstream), 103 planned, and 4 unsupported. `Config/Config.swift` declares no preferences itself; it serializes `Defaults.array` for import and export, which is tracked under [#18](https://github.com/amammay/gowindowmanager/issues/18).

## Evidence and known limits

- **Placement:** `geometry.go` implements the static layout catalogue; `geometry_test.go` covers layout and orientation cases. Placement geometry is not necessarily pixel-for-pixel Rectangle parity in every display arrangement.
- **Window/session ([#3](https://github.com/amammay/gowindowmanager/issues/3)):** `main.go`, `history.go`, and `history_test.go` cover focused-window commands, listener-session restore, bounded window history, and opt-in repeated maximize restore. `restore` cannot work in a one-shot process. A write the application constrains is reported as an error and leaves the window at the constrained frame; session history and the restore frame are unaffected, and the native read-back path for this is covered by fake tests only, not yet validated against real applications.
- **Transfer ([#6](https://github.com/amammay/gowindowmanager/issues/6)):** `geometry.go`, `geometry_test.go`, and `history_test.go` cover display ordering, screen transfer, and repeated monitor behavior using fake displays. Upstream display-space behavior and native display selection still need review.
- **Resize:** `geometry.go`, `geometry_test.go`, and `history_test.go` cover 14 resize actions and edge handling. Resize uses 30-point steps by default; in the listener, `sizeOffset` ([#5](https://github.com/amammay/gowindowmanager/issues/5)) sets the step for `larger`, `smaller`, `larger-height` and `smaller-height` (0 or less selects 30) and `widthStepSize` sets it for `larger-width` and `smaller-width` (0 selects 30, negative values are rejected), while one-shot commands always use 30. Shrinking is rejected below a minimum of 25% of the visible display dimension by default (at least 1 point); in the listener, `minimumWindowWidth` and `minimumWindowHeight` ([#5](https://github.com/amammay/gowindowmanager/issues/5)) set those fractions for `smaller`, `smaller-width`, `smaller-height` and the `halve-*` actions (as upstream, a value outside [0, 1] selects 0.25), while one-shot commands always use 25%. In the listener, `curtainChangeSize` ([#5](https://github.com/amammay/gowindowmanager/issues/5)) set to false disables edge pinning for the larger/smaller resize actions, and `smallerShrinksMaximizedHeight` set to true lets `smaller` shrink the height of a window pinned to the top and bottom edges; one-shot commands always use the defaults (curtain on, flag off). Resize also clamps/caps results to the selected visible frame; Rectangle can allow doubled windows to extend across displays in some Spaces configurations.
- **Grid/repeat ([#4](https://github.com/amammay/gowindowmanager/issues/4)):** static grid and band layouts exist. Repeat support includes third/fourth edge cycling and selected two-thirds/three-fourths transitions, but preference-driven multi-grid cycles and remaining repeated behavior are incomplete. Corner-third geometry is intentionally kept inside visible bounds on portrait/square displays, unlike the upstream off-screen results in those cases. `subsequent_test.go` verifies repeat transitions, resets, failed applies, and fake-display behavior.
- **Configuration ([#2](https://github.com/amammay/gowindowmanager/issues/2)):** seven subsequent-mode values are accepted and documented in README. `specified` (partial, [#5](https://github.com/amammay/gowindowmanager/issues/5)) centers a `specifiedWidth` x `specifiedHeight` window on the visible frame, with defaults of 1680 x 1050; the configured size applies only in the listener, while one-shot `rectanglego specified` always uses the defaults. Its oversized heights are not capped to the display, matching upstream. `almostMaximizeWidth` and `almostMaximizeHeight` ([#5](https://github.com/amammay/gowindowmanager/issues/5)) set the `almost-maximize` fractions in the listener, including its `cycle-monitor` repeat; as upstream, 0 or a value outside (0, 1] selects 0.9, and one-shot `rectanglego almost-maximize` always uses 0.9. The default is `none` here; Rectangle defaults to `resize`. Values do not imply complete behavior for every mode. `EncodeSettings` and `WriteSettingsFile` provide library-level atomic versioned writes; no CLI command writes settings yet, and writing a legacy document migrates it to `"version": 1`.
- **Native validation ([#3](https://github.com/amammay/gowindowmanager/issues/3)):** no automated test grabs live global hotkeys or mutates a real Accessibility window. Accessibility permission transitions, constrained application windows, actual Carbon conflict/rollback, and native multi-display behavior have not been fully validated. These checks are separate from pure/fake test results.

Run `go test ./...` and `go vet ./...` for the automated Go checks. A macOS+cgo build validates native compilation; the native checks above still require manual validation.
