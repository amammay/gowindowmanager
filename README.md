# rectanglego

A small macOS command line window placement prototype. It acts on the frontmost application's focused Accessibility window.

## Build

From this directory, run `go build -o "$PWD/rectanglego" .`. Requires Go 1.27 or later, macOS, cgo, and the Xcode Command Line Tools. There are no Go module dependencies.

## Continuous integration

GitHub Actions (`.github/workflows/ci.yml`) runs on pull requests and pushes to `main`. It checks gofmt, `go vet`, builds, and `go test` on macOS with cgo, builds and tests with `CGO_ENABLED=0` on Linux to confirm the non-darwin stub compiles, and runs the Rectangle action parity check. CI uses fake windows and displays and never registers hotkeys or moves windows. Native Accessibility and hotkey validation is manual and is not covered by CI.

## Accessibility access

On macOS 27.2.1, open **System Settings → Privacy & Security → Device Control and Data Access**. On versions that use the earlier label, choose **Accessibility** within **Privacy & Security**.

Enable your terminal app if it is listed and you run the CLI from that app. To add the executable, click **+**, press **⌘⇧G**, and navigate to the project root to select `rectanglego`. The program does not prompt for permission.

## Commands

`rectanglego actions` lists the static placement catalogue. `rectanglego <action>` runs one action; names use kebab case. The old `left`, `right`, and `maximize` names remain aliases for `left-half`, `right-half`, and `maximize`. A one-shot command may also use `rectanglego <action> --config settings.json` to read the same validated versioned or legacy settings used by the listener. Without `--config`, one-shot commands keep their existing defaults. Settings are fully loaded and validated before the command accesses a window. `restore` remains listener-session-only and has no one-shot history.

The catalogue covers halves, corners, orientation-aware thirds and fourths, sixth/eighth/ninth/twelfth/sixteenth grid cells, full-width vertical bands, centering, maximize-height, almost-maximize, the configurable `specified` size, directional edge placement, display transfers, and 14 size changes: larger/smaller, width/height changes, and directional halve/double actions. `display-one` through `display-nine` also accept numeric aliases such as `display-1`. By default, displays are ordered top-to-bottom then left-to-right, matching Rectangle; `screensOrderedByX` can select a different ordering. Transfer preserves contacted screen edges and insets where possible.

Resize actions use 30-point steps by default and treat windows within 5 points of an edge as edge-pinned. Shrinking is rejected if either dimension would fall below 25% of the visible display dimension by default (minimum 1 point); height-only shrinking may shrink a full-height window. A fully maximized window has a centered shrink path. The prototype clamps resize results inside the visible display and caps an oversized doubled dimension to fit; Rectangle's cross-display-space behavior can allow oversized doubled windows outside the current display.

`rectanglego listen` stays in the foreground until Ctrl-C or SIGTERM. It registers these default shortcuts:

| Shortcut | Action |
| --- | --- |
| Control+Option+Left | Left half |
| Control+Option+Right | Right half |
| Control+Option+Return | Maximize |

Use `rectanglego listen --config settings.json` to provide a JSON configuration. One-shot actions accept the same file with `rectanglego <action> --config settings.json`. The legacy file has a top-level `shortcuts` array. Each entry contains a physical key name and one or more modifiers (`Control`, `Option`, `Shift`, `Command`). Legacy entries use one `action` string. Versioned entries may instead use an ordered `actions` array to cycle actions on one registered chord:

```json
{
  "repeatedMaximizeRestoresPrevious": true,
  "subsequentExecutionMode": "none",
  "shortcuts": [
    { "key": "Left", "modifiers": ["Control", "Option"], "action": "left-half" },
    { "key": "Right", "modifiers": ["Control", "Option"], "action": "right-half" },
    { "key": "Return", "modifiers": ["Control", "Option"], "action": "maximize" }
  ]
}
```

The example above is the legacy listener format and remains supported. A versioned local settings document uses the same keys plus a required numeric `version`:

```json
{
  "version": 1,
  "shortcuts": [
    { "key": "Left", "modifiers": ["Control", "Option"], "actions": ["left-half", "right-half", "maximize"] }
  ],
  "repeatedMaximizeRestoresPrevious": false,
  "subsequentExecutionMode": "none"
}
```

When started with an explicit `--config`, the foreground listener reloads that file on SIGHUP. It validates the complete file before changing registrations. If new shortcuts conflict, it restores the prior registrations and keeps the previous settings and action history; cleanup or restoration failures stop the listener with an error. Listeners started without `--config` do not enable reload.

An entry must contain exactly one of `action` or `actions`; action groups must contain 2–32 distinct valid actions. The array order is the cycle order. A group starts at its first action when the focused window has no successful prior action in that group, its frame has changed, or a different chord was pressed; otherwise each press selects the action after that window's last successful group action and wraps at the end. Switching to a standalone action makes the next group press start at its first action. A failed placement does not advance the group. If the frame remains unchanged, the next press retries the action after the last successful one; if a constrained write changes the frame, the next press starts at the first action. Action history is per window and shared with the listener's normal action handling. Legacy settings accept only the single `action` form.

Version 1 is the local Go settings schema; its numeric version is independent of Rectangle's bundle version. Omitted fields use the defaults shown by `DefaultSettings`: the three built-in shortcuts, `false` for repeated maximize restore, `none` for subsequent execution, 1680 x 1050 for the `specified` size, 0 (meaning 0.9) for the two `almost-maximize` fractions, and `3` (`yThenMinX`) for `screensOrderedByX`. The versioned-only `screensOrderedByX` field accepts integer `1` (`midX`), `2` (`minX`), or `3` (`yThenMinX`); it orders screen selection for transfers and repeat-based display traversal. Legacy settings reject this key. The decoder accepts both document shapes. The library functions `EncodeSettings` and `WriteSettingsFile` can write settings atomically, always in the versioned format, so writing a legacy document migrates it to "version": 1; no CLI command writes settings yet, and migration storage is future work. Legacy JSON accepts omitted or `null` scalar options, and an empty mode string means `none`; `shortcuts: null` and `shortcuts: []` are invalid. Version 1 rejects explicit `null` scalar values and an empty mode string; omit a field to select its default. Both formats reject unknown top-level settings fields and validate shortcuts before the listener starts or a configured one-shot action accesses a window. See [issue #2](https://github.com/amammay/gowindowmanager/issues/2) for schema work and [issue #18](https://github.com/amammay/gowindowmanager/issues/18) for Rectangle configuration import/export.


The versioned document also accepts an optional `disabledApps` array of exact macOS Bundle IDs, for example `"disabledApps": ["com.example.editor"]`. It defaults to an empty array. When configured, matching focused-window actions are skipped by both `listen --config` and one-shot commands using `--config`; matching is case-sensitive and uses the Bundle ID from the same frontmost-app lookup as the Accessibility window. If a Bundle ID is unavailable while exclusions are configured, the action fails closed before display lookup, history changes, or placement. An empty list preserves the default behavior when metadata is unavailable. This focused-window policy does not cover mouse snapping, title-bar actions, or multi-window operations. The key is versioned-only; legacy documents containing it are rejected.

Supported physical keys are Left, Right, Up, Down, Return (also `enter`), Tab, Space, Escape, Delete, F1–F20, letters A–Z, top-row digits `0`–`9`, and the common US ANSI punctuation keys `Equal`, `Minus`, `LeftBracket`, `RightBracket`, `Backslash`, `Semicolon`, `Quote`, `Grave`, `Comma`, `Period`, and `Slash`. Numeric keypad keys use distinct names: `Keypad0`–`Keypad9`, `KeypadDecimal`, `KeypadMultiply`, `KeypadPlus`, `KeypadClear`, `KeypadDivide`, `KeypadEnter`, `KeypadMinus`, and `KeypadEquals`. These are distinct from top-row digits and Return. Carbon uses physical key codes; the letter, digit, and punctuation names refer to US ANSI key positions and do not translate across keyboard layouts. Configuration validation rejects unknown keys, modifiers, actions, missing modifiers, duplicate key/modifier combinations and lists over 32 shortcuts. All shortcuts must register before listening begins. If registration reports a conflict, quit Rectangle or another shortcut owner and retry; the prototype does not replace another app's shortcuts. Carbon exclusive registration catches exclusive conflicts, while macOS and non-exclusive registrations may not report every conflict.

`subsequentExecutionMode` accepts the seven values below. The prototype defaults to `none` to preserve its original static repeated-action behavior; Rectangle defaults to `resize`. Unknown values are rejected.

| Mode | Implemented repeated behavior |
| --- | --- |
| `none` | Apply the requested layout again. |
| `resize` | Four halves and four basic corners cycle width/height fractions 1/2 → 2/3 → 1/3 → 1/2. Corners cycle their width and keep height at 1/2 (with `cornerCycleExpansionAxis` set to `1` they cycle their height and keep width at 1/2) and stay anchored to their named corner. |
| `switch-sides` | Repeated left/right/top/bottom halves alternate to the opposite half. |
| `cycle-monitor` | Reapply an eligible action on the next screen in top-to-bottom/left-to-right order, wrapping at the end. Skips six size-delta actions, explicit display actions, and restore; halve/double actions are eligible. |
| `resize-and-cycle-quadrants` | Halves use the resize cycle. Four basic corners move row-major: top-left → top-right → bottom-left → bottom-right → top-left. Repeating a corner or requesting the currently occupied corner advances. |
| `across-monitor` | Repeated left/right halves move through ordered screens and wrap, landing on the opposite half. Top/bottom halves use vertically aligned neighbors; if none exist in that direction, they wrap to the farthest vertically opposite screen. Basic corners stay static. |
| `across-and-resize` | Half actions move to adjacent screens without wrapping, then cycle size at an edge or on a single display. Vertical moves require horizontal screen overlap. Basic corners cycle like `resize`. |

All seven mode values are accepted. Implemented repeated behavior includes the documented half and basic-corner cycles, plus ordinary eighth, ninth, twelfth, and sixteenth grid actions cycling row-major through every cell; repeating the first or last vertical sixth/eighth action also cycles through all bands, with first moving forward and last backward. These bands split the width in landscape and the height in portrait; other vertical-band actions remain static. First/last-third and first/last-fourth transitions and two-thirds/three-fourths toggles are also implemented. Twelfths use a 4-by-3 landscape grid and 3-by-4 portrait grid; sixteenths use 4-by-4 in both orientations. Multi-display `cycle-monitor` takes precedence; on one display these grid and band actions cycle. These grid and band repeats remain static in `none` mode. Other Rectangle repeat behavior remains partial or pending. See [PARITY.md](PARITY.md) for the action-by-action map, behavior limits, deliberate differences, and validation status.

The optional `repeatedMaximizeRestoresPrevious` setting makes a second consecutive `maximize` or `almost-maximize` on the same window restore the frame from immediately before that maximize. It takes precedence over `cycle-monitor` for that repeated maximize. Moving or resizing the window externally resets the repeat state. Bind `restore` as an action to use it while the listener runs; it returns the window to its saved frame. History belongs to that listener session, is tracked separately for up to 128 windows, and is discarded when the listener exits. A one-shot `rectanglego restore` reports that no session history exists.

The versioned document also accepts optional `specifiedWidth` and `specifiedHeight` numbers for the `specified` action, which resizes the focused window and centers it on the visible frame of its display. Each value must be a finite number greater than zero; explicit `null`, zero, negative, or non-numeric values are rejected, and omitting a key selects 1680 and 1050. A value of 1 or less is a fraction of the visible width or height, and larger values are points. A width above the display width is capped to it, but a height above the display height is not capped, matching Rectangle: the window can extend past the top or bottom of the display. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener and one-shot commands with `--config` use the configured size; without `--config`, one-shot `rectanglego specified` uses the 1680 x 1050 defaults. Repeating `specified` does not cycle it across displays in `cycle-monitor` mode.

The versioned document also accepts optional `almostMaximizeWidth` and `almostMaximizeHeight` numbers for the `almost-maximize` action: each is a fraction of the visible width or height, and the window is centered. As in Rectangle, the default is 0, and 0 or any value outside (0, 1] selects 0.9. Explicit `null` and non-numeric values are rejected. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener uses the configured fractions, including when `cycle-monitor` moves a repeated `almost-maximize` to the next display. A one-shot command uses the configured fractions with `--config`, or 0.9 without it.

The versioned document also accepts optional `sizeOffset` and `widthStepSize` numbers for the resize actions. `sizeOffset` (default 0) is the step in points for `larger`, `smaller`, `larger-height` and `smaller-height`; as in Rectangle, a value of 0 or less selects 30. `widthStepSize` (default 30) is the step for `larger-width` and `smaller-width`; 0 selects 30 and negative values are rejected. Explicit `null` and non-numeric values are rejected. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener and configured one-shot commands use the configured steps; one-shot resize commands without `--config` use 30 points. The halve and double actions (`halve-*`, `double-*`) are unaffected.

The versioned document also accepts optional `minimumWindowWidth` and `minimumWindowHeight` numbers: the smallest width and height, as fractions of the visible display, that `smaller`, `smaller-width`, `smaller-height` and the `halve-*` actions may produce; a shrink that would go below either minimum leaves the window unchanged. As in Rectangle, both default to 0.25, 0 means a 1-point minimum, and a value below 0 or above 1 selects 0.25. Explicit `null` and non-numeric values are rejected. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener uses the configured fractions, including when `cycle-monitor` moves a repeated `halve-*` action to the next display. One-shot commands use the configured fractions with `--config`, or 0.25 without it.

The versioned document also accepts optional `curtainChangeSize` and `smallerShrinksMaximizedHeight` booleans for the resize actions. `curtainChangeSize` (default `true`) keeps a window pinned to the screen edges it touches while `larger`, `smaller`, `larger-width`, `smaller-width`, `larger-height` and `smaller-height` run; set it to `false` for a centered resize instead. `smallerShrinksMaximizedHeight` (default `false`) lets the combined `smaller` action shrink the height of a window pinned to the top and bottom edges, as `smaller-height` always does. Explicit `null` and non-boolean values are rejected. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener and configured one-shot commands use the configured values; one-shot commands without `--config` use the defaults (curtain on, flag off).

The versioned document also accepts an optional `centeredDirectionalMove` boolean for `move-left`, `move-right`, `move-up` and `move-down`. By default (`true`, as in Rectangle) a moved window is also centered on the other axis; set it to `false` to keep the window's position on that axis (a window at least as tall or wide as the visible display is still pinned to its start). Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. The listener and configured one-shot commands use the configured value. The `cycle-monitor` repeat always centers.

The versioned document also accepts an optional `resizeOnDirectionalMove` boolean for `move-left`, `move-right`, `move-up` and `move-down`. When `true` (the default is `false`, as in Rectangle), the move also resizes the window along the move axis: the first move makes it half of the visible display's width (left/right) or height (up/down), and repeating the same move on the unmoved window cycles through 2/3, 1/3 and back to 1/2. The cycle sizes are fixed. `centeredDirectionalMove` still controls the other axis. Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. The listener uses the configured value for its move cycles. A one-shot command with `--config` applies the first move size (1/2); without `--config` it does not resize. In `cycle-monitor` mode with several displays a repeated move goes to the next display without resizing, and Rectangle's movement across displays on repeated moves is not implemented.

The versioned document also accepts an optional `centerHalfCycles` boolean for `center-half`. When `true` (the default is `false`, as in Rectangle), repeating `center-half` on the unmoved window cycles its size through 2/3, 1/3 and back to 1/2 of the visible display, along the width on a landscape display and along the height otherwise. The cycle sizes are fixed. Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. The listener uses the configured value in every repeat mode, while one-shot commands never cycle; in `cycle-monitor` mode with several displays a repeated `center-half` goes to the next display at 1/2 instead, and Rectangle's cycling of `center-half` in the resizing repeat modes without this setting is not implemented.

The versioned document also accepts an optional `halvesPreserveOtherAxisSize` boolean for `left-half`, `right-half`, `top-half` and `bottom-half`. When `true` (the default is `false`, as in Rectangle), a half action changes only its own axis for a window that is already tiled: `left-half` followed by `top-half` gives the top-left quarter, `bottom-half` then expands that quarter back to the left half, and `right-half` on a left half expands it to the full visible display. A window that is not tiled, and a plain half given the same action again, behave as without the setting. Tiled columns and rows are recognized at 1/2, 2/3, 1/3, 1/4 and 3/4 of the visible display within 10 points. Inside a quarter, the action for the edge the window is docked to cycles that axis through 2/3, 1/3 and back to 1/2 in the `resize`, `across-and-resize` and `resize-and-cycle-quadrants` modes and leaves the window alone in the other modes. Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. The listener and one-shot commands with `--config` use the configured value. Rectangle's recognition of gap-inset windows, custom split ratios and selected cycle sizes is not implemented.

The versioned document also accepts an optional `cornerCycleExpansionAxis` integer for the repeat cycle of `top-left`, `top-right`, `bottom-left` and `bottom-right` in the `resize` and `across-and-resize` modes. `0` (horizontal, the default, as in Rectangle) cycles the corner's width through 1/2, 2/3 and 1/3 of the visible display while its height stays at 1/2; `1` (vertical) cycles the height instead while the width stays at 1/2. The window stays anchored to its named corner either way. Other integers, explicit `null` and non-integer values are rejected; Rectangle instead falls back to horizontal for an unknown value. This key exists only in the versioned format; a legacy document that contains it is rejected. The setting has no effect in the other repeat modes or on a first placement, so one-shot commands are unaffected. The cycle sizes are fixed; Rectangle's selected cycle sizes, custom split ratios and cooperative corner resize are not implemented.

This is a partial implementation. The CLI exposes 131 one-shot actions and `restore`, which only works from a running listener session. The [action map](PARITY.md#action-name-map) distinguishes implemented placements, partial behavior, and absent actions. Native Accessibility, hotkey-conflict, and multi-display checks remain unperformed; pure Go tests do not validate those operating-system behaviors.

Upstream Rectangle preferences are inventoried in [`docs/preference-inventory.tsv`](docs/preference-inventory.tsv); upstream preferences not listed there as `supported` are not read by this tool.

## Native validation

Native Accessibility placement, permission transitions, negative-origin display behavior, and Carbon conflict handling are not covered by CI. Their opt-in macOS test matrix is in [`docs/native-validation.md`](docs/native-validation.md); all live cases remain pending until someone records results there. Automated Go tests cover pure geometry, JSON validation, and fake listener-session history only. See [PARITY.md](PARITY.md) for scope and validation status. Rectangle-derived layout and transfer algorithms retain the upstream MIT notices in [RECTANGLE-LICENSE.txt](RECTANGLE-LICENSE.txt).
