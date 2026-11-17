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

The catalogue covers halves, corners, orientation-aware thirds and fourths, sixth/eighth/ninth/twelfth/sixteenth grid cells, full-width vertical bands, centering, maximize-height, almost-maximize, the configurable `specified` size, directional edge placement, display transfers, `tile-active-app`, `cascade-active-app`, and 14 size changes: larger/smaller, width/height changes, and directional halve/double actions. Both active-app actions arrange eligible windows belonging to the focused app on the focused window’s display. They preserve the macOS Accessibility window-list order, which can differ from Rectangle’s enumeration order. Windows on other displays and nonstandard windows, including sheets and dialogs, are skipped. Minimized, hidden, or fullscreen windows are skipped when Accessibility reports those states; unavailable state attributes cannot be verified. When using `--config`, `disabledApps` excludes the entire focused app before enumeration. `tile-active-app` fills a row-major grid. `cascade-active-app` uses 30-point offsets by default (see `cascadeAllDeltaSize` below), sizes windows from the first AX window up to the available visible bounds, and rotates that first window to the final cascade position. Offsets shrink as needed on small displays to keep every target inside the visible frame. Rectangle brings each cascaded window to the front; this implementation only applies frames, so z-order changes are not reproduced. Successful batch placements clear repeat state for already tracked windows while preserving their restore frames; they do not create restore history for previously untracked windows. The remaining multi-window actions are not implemented yet. `display-one` through `display-nine` also accept numeric aliases such as `display-1`. By default, displays are ordered top-to-bottom then left-to-right, matching Rectangle; `screensOrderedByX` can select a different ordering. Transfer preserves contacted screen edges and insets where possible.

Resize actions use 30-point steps by default and treat windows within 5 points of an edge as edge-pinned. Shrinking is rejected if either dimension would fall below 25% of the visible display dimension by default (minimum 1 point); height-only shrinking may shrink a full-height window. A fully maximized window has a centered shrink path. The prototype clamps resize results inside the visible display and caps an oversized doubled dimension to fit; Rectangle's cross-display-space behavior can allow oversized doubled windows outside the current display.

`rectanglego listen` stays in the foreground until Ctrl-C or SIGTERM. It registers these default shortcuts:

| Shortcut | Action |
| --- | --- |
| Control+Option+Left | Left half |
| Control+Option+Right | Right half |
| Control+Option+Return | Maximize |

Use `rectanglego listen --config settings.json` to provide a JSON configuration. One-shot actions accept the same file with `rectanglego <action> --config settings.json`. The legacy file has a top-level `shortcuts` array. Each entry contains a physical key name and one or more modifiers (`Control`, `Option`, `Shift`, `Command`); an entry with no modifiers is rejected unless the versioned `allowAnyShortcut` is `true`, as described below. Legacy entries use one `action` string. Versioned entries may instead use an ordered `actions` array to cycle actions on one registered chord:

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

Versioned settings accept an optional `shortcutPreset` selector: `go` (the default and existing built-in shortcuts), `spectacle`, or `rectangle-recommended`. If `shortcuts` is present, that explicit list takes precedence over the preset; unknown preset values are still rejected. The settings encoder writes the resolved shortcut list alongside non-Go preset tags, so the list remains authoritative if the tag is later edited. The Rectangle presets map the pinned defaults for actions supported here. The recommended preset omits Rectangle’s `centerTwoThirds` binding because upstream enables it only for installs above version 94. The selector is versioned-only; legacy parsing remains unchanged, and a versioned file with neither a selector nor an explicit list uses the existing Go shortcuts.

The versioned `allowAnyShortcut` boolean defaults to `false`. When `true`, a shortcut may have an empty `modifiers` list, for example `{ "key": "F13", "modifiers": [], "action": "maximize" }`, which registers the bare key globally. It lifts only the at-least-one-modifier requirement: key names, duplicate chords, actions, modifier names and the 32-shortcut limit are still enforced. Legacy documents do not accept it, and `null` or a non-boolean value is rejected.

When started with an explicit `--config`, the foreground listener reloads that file on SIGHUP. It validates the complete file before changing registrations. If new shortcuts conflict, it restores the prior registrations and keeps the previous settings and action history; cleanup or restoration failures stop the listener with an error. Listeners started without `--config` do not enable reload.

An entry must contain exactly one of `action` or `actions`; action groups must contain 2–32 distinct valid actions. The array order is the cycle order. A group starts at its first action when the focused window has no successful prior action in that group, its frame has changed, or a different chord was pressed; otherwise each press selects the action after that window's last successful group action and wraps at the end. Switching to a standalone action makes the next group press start at its first action. A failed placement does not advance the group. If the frame remains unchanged, the next press retries the action after the last successful one; if a constrained write changes the frame, the next press starts at the first action. Action history is per window and shared with the listener's normal action handling. `tile-active-app` and `cascade-active-app` are supported as single actions but cannot be included in an action group. Legacy settings accept only the single `action` form.

Version 1 is the local Go settings schema; its numeric version is independent of Rectangle's bundle version. Omitted fields use the defaults shown by `DefaultSettings`: the `go` shortcut preset (the three built-in shortcuts), `false` for repeated maximize restore, `none` for subsequent execution, 1680 x 1050 for the `specified` size, 0 (meaning 0.9) for the two `almost-maximize` fractions, and `3` (`yThenMinX`) for `screensOrderedByX`. The versioned-only `screensOrderedByX` field accepts integer `1` (`midX`), `2` (`minX`), or `3` (`yThenMinX`); it orders screen selection for transfers and repeat-based display traversal. Legacy settings reject this key. The decoder accepts both document shapes. The library functions `EncodeSettings` and `WriteSettingsFile` can write settings atomically, always in the versioned format, so writing a legacy document migrates it to "version": 1; no CLI command writes settings yet, and migration storage is future work. Legacy JSON accepts omitted or `null` scalar options, and an empty mode string means `none`; `shortcuts: null` and `shortcuts: []` are invalid. Version 1 rejects explicit `null` scalar values and an empty mode string; omit a field to select its default. Both formats reject unknown top-level settings fields and validate shortcuts before the listener starts or a configured one-shot action accesses a window. See [issue #2](https://github.com/amammay/gowindowmanager/issues/2) for schema work and [issue #18](https://github.com/amammay/gowindowmanager/issues/18) for Rectangle configuration import/export.


The versioned document also accepts an optional `disabledApps` array of exact macOS Bundle IDs, for example `"disabledApps": ["com.example.editor"]`. It defaults to an empty array. When configured, matching focused-window actions are skipped by both `listen --config` and one-shot commands using `--config`; matching is case-sensitive and uses the Bundle ID from the same frontmost-app lookup as the Accessibility window. If a Bundle ID is unavailable while exclusions are configured, the action fails closed before display lookup, history changes, or placement. An empty list preserves the default behavior when metadata is unavailable. Active-app batch actions apply the same exclusion check before enumerating windows. This policy does not cover mouse snapping or title-bar actions. The key is versioned-only; legacy documents containing it are rejected.

Supported physical keys are Left, Right, Up, Down, Return (also `enter`), Tab, Space, Escape, Delete, F1–F20, letters A–Z, top-row digits `0`–`9`, and the common US ANSI punctuation keys `Equal`, `Minus`, `LeftBracket`, `RightBracket`, `Backslash`, `Semicolon`, `Quote`, `Grave`, `Comma`, `Period`, and `Slash`. Numeric keypad keys use distinct names: `Keypad0`–`Keypad9`, `KeypadDecimal`, `KeypadMultiply`, `KeypadPlus`, `KeypadClear`, `KeypadDivide`, `KeypadEnter`, `KeypadMinus`, and `KeypadEquals`. These are distinct from top-row digits and Return. Carbon uses physical key codes; the letter, digit, and punctuation names refer to US ANSI key positions and do not translate across keyboard layouts. Configuration validation rejects unknown keys, modifiers, actions, missing modifiers (unless `allowAnyShortcut` is `true`), duplicate key/modifier combinations and lists over 32 shortcuts. All shortcuts must register before listening begins. If registration reports a conflict, quit Rectangle or another shortcut owner and retry; the prototype does not replace another app's shortcuts. Carbon exclusive registration catches exclusive conflicts, while macOS and non-exclusive registrations may not report every conflict.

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

All seven mode values are accepted. Implemented repeated behavior includes the documented half and basic-corner cycles, plus ordinary eighth, ninth, twelfth, and sixteenth grid actions cycling row-major through every cell; the four corner-third actions cycle through top-left, top-right, bottom-left, and bottom-right in that order; repeating the first or last vertical sixth/eighth action also cycles through all bands, with first moving forward and last backward. These sixth/eighth bands split the width in landscape and the height in portrait. The four corner-sixth actions cycle through the six sixth cells in visual row-major order, with left corners stepping forward and right corners backward, in any non-`none` mode. The center sixths cycle through compound two-sixth cells in any non-`none` mode: landscape `top-center-sixth` goes top-center, top-right-two, top-left-two, and portrait goes top-center, bottom-left-two, top-left-two; the bottom variants follow Rectangle's order for each orientation. The step depends on the last applied cell, and the cycle returns to the ordinary center cell. With any non-`none` repeat mode, top and bottom vertical thirds also cycle through the top, middle, and bottom third, and top/bottom vertical two-thirds toggle sizes when the same sub-action is repeated. Their cross-request transitions follow the last successful action and resulting sub-action; mode `none` keeps all five actions static. First/last-third and first/last-fourth transitions, two-thirds/three-fourths toggles, are also implemented. A different corner-third shortcut starts at that requested corner; repeating that same shortcut continues the shared rightward corner order. Twelfths use a 4-by-3 landscape grid and 3-by-4 portrait grid; sixteenths use 4-by-4 in both orientations. Multi-display `cycle-monitor` takes precedence; on one display these grid and band actions cycle unless `traverseSingleScreen` makes `cycle-monitor` reapply the requested layout. These grid and band repeats remain static in `none` mode. Other Rectangle repeat behavior remains partial or pending. See [PARITY.md](PARITY.md) for the action-by-action map, behavior limits, deliberate differences, and validation status.


The versioned settings also accept an optional `thirdsAndFourthsAcrossDisplays` boolean (default `false`). In `across-monitor` mode, repeating `first-third` or `first-fourth` moves to the previous display in `screensOrderedByX` order and places the window at that display’s last edge; repeating `last-third` or `last-fourth` moves to the next display and places it at the first edge. The destination action and edge are recorded so the opposite edge shortcut can continue traversing. With one display, or when the setting is false, existing same-display behavior applies. Other repeat modes and one-shot commands are unaffected. Explicit `null` and non-boolean values are rejected; this key is versioned-only.

The optional `repeatedMaximizeRestoresPrevious` setting makes a second consecutive `maximize` or `almost-maximize` on the same window restore the frame from immediately before that maximize. It takes precedence over `cycle-monitor` for that repeated maximize. Moving or resizing the window externally resets the repeat state. Bind `restore` as an action to use it while the listener runs; it returns the window to its saved frame. History belongs to that listener session, is tracked separately for up to 128 windows, and is discarded when the listener exits. A one-shot `rectanglego restore` reports that no session history exists.

The versioned document also accepts optional `specifiedWidth` and `specifiedHeight` numbers for the `specified` action, which resizes the focused window and centers it on the visible frame of its display. Each value must be a finite number greater than zero; explicit `null`, zero, negative, or non-numeric values are rejected, and omitting a key selects 1680 and 1050. A value of 1 or less is a fraction of the visible width or height, and larger values are points. A width above the display width is capped to it, but a height above the display height is not capped, matching Rectangle: the window can extend past the top or bottom of the display. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener and one-shot commands with `--config` use the configured size; without `--config`, one-shot `rectanglego specified` uses the 1680 x 1050 defaults. Repeating `specified` does not cycle it across displays in `cycle-monitor` mode.

The versioned document also accepts optional `almostMaximizeWidth` and `almostMaximizeHeight` numbers for the `almost-maximize` action: each is a fraction of the visible width or height, and the window is centered. As in Rectangle, the default is 0, and 0 or any value outside (0, 1] selects 0.9. Explicit `null` and non-numeric values are rejected. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener uses the configured fractions, including when `cycle-monitor` moves a repeated `almost-maximize` to the next display. A one-shot command uses the configured fractions with `--config`, or 0.9 without it.

The versioned document also accepts optional `sizeOffset` and `widthStepSize` numbers for the resize actions. `sizeOffset` (default 0) is the step in points for `larger`, `smaller`, `larger-height` and `smaller-height`; as in Rectangle, a value of 0 or less selects 30. `widthStepSize` (default 30) is the step for `larger-width` and `smaller-width`; 0 selects 30 and negative values are rejected. Explicit `null` and non-numeric values are rejected. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener and configured one-shot commands use the configured steps; one-shot resize commands without `--config` use 30 points. The halve and double actions (`halve-*`, `double-*`) are unaffected.

The versioned document also accepts optional `horizontalSplitRatio` and `verticalSplitRatio` numbers, the percentages of the visible display given to the left and top sides. Both default to 50. For example:

```json
{
  "version": 1,
  "horizontalSplitRatio": 60,
  "verticalSplitRatio": 30
}
```

With `60`, `left-half` takes 60% of the width and `right-half` the remaining 40%, right-aligned; with `30`, `top-half` takes 30% of the height and `bottom-half` the rest. The same shares apply to the four basic corners, whose width and height come from the matching side on each axis. Omitting a ratio or setting it to `0` selects 50. Other values must be from 1 to 99 and may be fractional; values outside that range, `null` and non-numeric values are rejected, naming the key. The ratios apply to the first placement of the halves and basic corners in the listener and in configured one-shot commands, to the base size of repeat cycles (2/3 and 1/3 are unchanged), to `switch-sides` and across-monitor half moves, to the half replayed by `attemptMatchOnNextPrevDisplay`, and to the docked placement of `halvesPreserveOtherAxisSize`. Window gaps apply to the result afterwards. Center-half, thirds, fourths, grids, `move-*` actions and display transfers do not use them. Cooperative corner resize, which learns ratios from windows, is not implemented. Both keys are versioned-only, and a legacy document that contains either is rejected. The versioned document also accepts an optional `cascadeAllDeltaSize` number, the offset in points used by `cascade-active-app`. It defaults to 30; as upstream, 0 also selects 30. Negative, non-finite, `null` and non-numeric values are rejected. Like the other versioned-only number settings, a legacy document that contains it is rejected. The listener and configured one-shot commands use the configured offset; one-shot commands without `--config` use 30 points.

The versioned document also accepts optional screen edge gap numbers, `screenEdgeGapTop`, `screenEdgeGapBottom`, `screenEdgeGapLeft` and `screenEdgeGapRight`, each in points and defaulting to 0. As upstream's `adjustedVisibleFrame` does, they inset each display's usable (visible) frame: the top and bottom edges move inward by the top and bottom values, and the left and right edges by the left and right values. Negative values extend the usable frame, and `Frame` is never changed. The optional `screenEdgeGapsOnMainScreenOnly` boolean (default `false`) limits the gaps to the primary display. The listener, configured one-shot commands and multi-window actions place windows inside the inset frame. A display whose inset would leave its width or height below 1 point keeps its unadjusted frame; this safety guard is a deliberate difference from upstream. Values must be finite numbers. Explicit `null` and non-numeric values are rejected, and a legacy document that contains these keys is rejected. The notch-specific `screenEdgeGapTopNotch` and `ignoreMenuBar` are not implemented.

```json
{
  "version": 1,
  "screenEdgeGapTop": 24,
  "screenEdgeGapBottom": 8,
  "screenEdgeGapLeft": 8,
  "screenEdgeGapRight": 8,
  "screenEdgeGapsOnMainScreenOnly": true
}
```

The versioned document also accepts optional window gap settings: `gapSize`, a number of points defaulting to `0`; `skipGapTopEdge`, a boolean defaulting to `false`; and `applyGapsToMaximize` and `applyGapsToMaximizeHeight`, both booleans defaulting to `true`. Zero and negative `gapSize` values disable gaps, and values must be finite. When `gapSize` is positive, the listener and configured one-shot commands keep windows apart from each other and from the screen edges, as upstream does: a shared side of a placement receives half the gap and every other side the full gap, so two adjacent halves are separated by one full gap. Layout actions such as halves, corners, thirds, grid cells and `center-half` are gapped on both axes. `maximize` is gapped unless `applyGapsToMaximize` is `false`, and `maximize-height` is gapped vertically unless `applyGapsToMaximizeHeight` is `false`. `move-left` and `move-right` gap the horizontal axis, and `move-up` and `move-down` the vertical axis, only when `resizeOnDirectionalMove` is `true`. `skipGapTopEdge` leaves a gapped placement's top edge flush when that edge is not shared with a neighbour. Gaps are not applied to `almost-maximize`, `center`, `center-prominently`, `specified`, the resize and display-transfer actions, restores, or the multi-window actions. With a positive gap, display transfers treat a window within `4 + gapSize` points of a screen edge as touching it, so a gap-inset maximized window keeps its inset on the destination. Explicit `null`, non-numeric and non-finite values are rejected, and a legacy document that contains these keys is rejected.

```json
{
  "version": 1,
  "gapSize": 10,
  "skipGapTopEdge": false,
  "applyGapsToMaximize": true,
  "applyGapsToMaximizeHeight": true
}
```

The versioned document also accepts optional `minimumWindowWidth` and `minimumWindowHeight` numbers: the smallest width and height, as fractions of the visible display, that `smaller`, `smaller-width`, `smaller-height` and the `halve-*` actions may produce; a shrink that would go below either minimum leaves the window unchanged. As in Rectangle, both default to 0.25, 0 means a 1-point minimum, and a value below 0 or above 1 selects 0.25. Explicit `null` and non-numeric values are rejected. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener uses the configured fractions, including when `cycle-monitor` moves a repeated `halve-*` action to the next display. One-shot commands use the configured fractions with `--config`, or 0.25 without it.

The versioned document also accepts optional `curtainChangeSize` and `smallerShrinksMaximizedHeight` booleans for the resize actions. `curtainChangeSize` (default `true`) keeps a window pinned to the screen edges it touches while `larger`, `smaller`, `larger-width`, `smaller-width`, `larger-height` and `smaller-height` run; set it to `false` for a centered resize instead. `smallerShrinksMaximizedHeight` (default `false`) lets the combined `smaller` action shrink the height of a window pinned to the top and bottom edges, as `smaller-height` always does. Explicit `null` and non-boolean values are rejected. These keys exist only in the versioned format; a legacy document that contains them is rejected. The listener and configured one-shot commands use the configured values; one-shot commands without `--config` use the defaults (curtain on, flag off).

The versioned document also accepts an optional `centeredDirectionalMove` boolean for `move-left`, `move-right`, `move-up` and `move-down`. By default (`true`, as in Rectangle) a moved window is also centered on the other axis; set it to `false` to keep the window's position on that axis (a window at least as tall or wide as the visible display is still pinned to its start). Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. The listener and configured one-shot commands use the configured value. The `cycle-monitor` repeat always centers.

The versioned document also accepts an optional `resizeOnDirectionalMove` boolean for `move-left`, `move-right`, `move-up` and `move-down`. When `true` (the default is `false`, as in Rectangle), the move also resizes the window along the move axis: the first move makes it half of the visible display's width (left/right) or height (up/down), and repeating the same move on the unmoved window follows `selectedCycleSizes` (default order 1/2, 2/3, 1/3). `centeredDirectionalMove` still controls the other axis. Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. The listener uses the configured value for its move cycles. A one-shot command with `--config` applies the first move size (1/2); without `--config` it does not resize. In `cycle-monitor` mode with several displays a repeated move goes to the next display without resizing, and Rectangle's movement across displays on repeated moves is not implemented.

The versioned document accepts an optional integer `selectedCycleSizes` bitmask, following Rectangle's `CycleSize` raw values: bit 0 selects 2/3, bit 1 selects 1/2, bit 2 selects 1/3, bit 3 selects 1/4, and bit 4 selects 3/4. Omission uses Rectangle's default selection (1/2, 2/3, 1/3); explicit `0` is valid and leaves repeat-size actions at their base half size. Unknown bits, negative values, fractions, strings, and `null` are rejected. Selected entries are ordered half, two-thirds, three-quarters, one-quarter, one-third, with unselected entries omitted. If half is selected, the first action places a half and the first repeat advances to the next selected size; without half, the first repeat uses the first selected size. The listener applies this selection to ordinary side-half, corner-half, center-half, and configured directional-resize cycles. A reload changing the bitmask restarts size progression using the new selection; a failed placement does not commit cycle progress. One-shot commands keep their existing static geometry. Cooperative corner resize and the separate `halvesPreserveOtherAxisSize` cycle path do not use this preference yet. There is no separate `cycleSizesIsChanged` key: explicit field presence selects the custom bitmask, including zero.

The versioned document also accepts an optional `centerHalfCycles` boolean for `center-half`. When `true` (the default is `false`, as in Rectangle), repeating `center-half` on the unmoved window cycles its size through 2/3, 1/3 and back to 1/2 of the visible display, along the width on a landscape display and along the height otherwise. When false, the `resize`, `across-and-resize` and `resize-and-cycle-quadrants` modes still cycle `center-half` by default; other repeat modes keep its static half placement. The cycle sizes are fixed. Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. One-shot commands never cycle. In `cycle-monitor` mode with several displays, a repeated `center-half` goes to the next display at 1/2 instead of cycling locally. On one display, `traverseSingleScreen` makes that mode reapply the half rather than cycle.

The versioned document also accepts an optional `halvesPreserveOtherAxisSize` boolean for `left-half`, `right-half`, `top-half` and `bottom-half`. When `true` (the default is `false`, as in Rectangle), a half action changes only its own axis for a window that is already tiled: `left-half` followed by `top-half` gives the top-left quarter, `bottom-half` then expands that quarter back to the left half, and `right-half` on a left half expands it to the full visible display. A window that is not tiled, and a plain half given the same action again, behave as without the setting. Tiled columns and rows are recognized at 1/2, 2/3, 1/3, 1/4 and 3/4 of the visible display within 10 points. Inside a quarter, the action for the edge the window is docked to cycles that axis through 2/3, 1/3 and back to 1/2 in the `resize`, `across-and-resize` and `resize-and-cycle-quadrants` modes and leaves the window alone in the other modes. Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. The listener and one-shot commands with `--config` use the configured value. Tiled columns and rows are also recognized at the configured split ratios (see `horizontalSplitRatio` below), and the docked placement uses them. Rectangle's recognition of gap-inset windows and selected cycle sizes is not implemented.

The versioned document also accepts an optional `cornerCycleExpansionAxis` integer for the repeat cycle of `top-left`, `top-right`, `bottom-left` and `bottom-right` in the `resize` and `across-and-resize` modes. `0` (horizontal, the default, as in Rectangle) cycles the corner's width through 1/2, 2/3 and 1/3 of the visible display while its height stays at 1/2; `1` (vertical) cycles the height instead while the width stays at 1/2. The window stays anchored to its named corner either way. Other integers, explicit `null` and non-integer values are rejected; Rectangle instead falls back to horizontal for an unknown value. This key exists only in the versioned format; a legacy document that contains it is rejected. The setting has no effect in the other repeat modes or on a first placement, so one-shot commands are unaffected. The cycle sizes are fixed; Rectangle's selected cycle sizes and cooperative corner resize are not implemented. The base size of the corner cycle follows `horizontalSplitRatio` and `verticalSplitRatio`, described below.

The versioned document also accepts an optional `centerAcrossDisplays` boolean (default `false`) and an optional `autoMaximize` boolean (default `true`) for display moves. With `centerAcrossDisplays` set to `true`, `next-display`, `previous-display` and the indexed `display-*` actions center the window on the destination display instead of the edge-preserving transfer, unless the `attemptMatchOnNextPrevDisplay` replay applies. If `attemptMatchOnNextPrevDisplay` is also `true`, a window that the replay does not cover keeps its proportional position on the destination. With `autoMaximize` set to `true` (the default), a window whose last action was `maximize` is maximized on the destination and the maximize carries over to the next display move when `centerAcrossDisplays` is on. With `centerAcrossDisplays` off, `autoMaximize` set to `false` centers a window that fills its display on the destination instead of spanning it. The indexed `display-*` actions honour `autoMaximize` like `next-display` and `previous-display`, which differs from upstream Rectangle, whose indexed action always centers a maximized window. One-shot commands use `centerAcrossDisplays` for the destination placement, but they keep no maximize history, so `autoMaximize` affects only the placement when `centerAcrossDisplays` is off. Both keys are versioned-only; explicit `null` and non-boolean values are rejected, and a legacy document that contains either key is rejected.

The versioned document also accepts an optional `attemptMatchOnNextPrevDisplay` boolean for display moves. When `true` (the default is `false`, as in Rectangle), `next-display`, `previous-display` and the indexed `display-*` actions on a window the listener placed, and has not moved since, replay its last layout action on the destination display instead of the edge-preserving transfer, so a half, third, corner or maximize keeps its shape on the new display; a further move replays it again. Resize, specified and move actions are not replayed, and a window without a replayable action, a display targeting its current display, or a single display keeps the ordinary transfer. When `centerAcrossDisplays` is also `true`, the relative-position fallback applies to a window the replay does not cover. Explicit `null` and non-boolean values are rejected, and the key exists only in the versioned format. One-shot commands keep no history, so the setting has no effect on them.

The versioned document also accepts an optional `traverseSingleScreen` boolean for repeat-based display traversal when exactly one display is connected. When `true` (the default is `false`, as in Rectangle), the single display counts as its own adjacent display: in `across-monitor` mode repeating `left-half` or `right-half` on the unmoved window alternates between the two halves of that display, and in `cycle-monitor` mode repeating an eligible action reapplies it in place instead of cycling thirds or grid cells. Top/bottom halves, `across-and-resize`, the display transfer actions and setups with two or more displays are unaffected. Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected. One-shot commands keep no repeat history, so the setting has no effect on them.

The versioned document also accepts an optional `useCursorScreenDetection` boolean (default `false`, as in Rectangle). When `true` and several displays are connected, keyboard actions treat the display under the mouse cursor as the window's current display: half, grid, maximize, move, repeat and display-transfer actions are computed from that display instead of the one the window overlaps most. If the cursor is on no display, or only one display is connected, the window's own display is used as before. Screen edge gaps apply to the cursor's display. Multi-window actions (`tile-active-app` and `cascade-active-app`) still use the focused window's display. One-shot commands honour the setting when a `--config` file enables it. Explicit `null` and non-boolean values are rejected. This key exists only in the versioned format; a legacy document that contains it is rejected.

The versioned document also accepts two optional boolean keys for moving the mouse cursor, both defaulting to `false` as in Rectangle. `moveCursor`, when `true`, warps the cursor to the center of the window's new frame after a successful keyboard-shortcut action in the listener. It applies only to keyboard shortcuts, so one-shot commands and `open-url` do not warp for it. `moveCursorAcrossDisplays`, when `true`, warps the cursor to the center of the new frame after any successful action, from the listener or a one-shot command given `--config`, that leaves the window on a different display than it was on before the action. Both warp only after the window was placed, including by `restore` and by a repeated maximize that restores the previous frame. A failed or constrained placement never warps, multi-window actions (`tile-active-app` and `cascade-active-app`) never warp, and a failed warp does not make the action fail. With both keys `true` and a display change, the cursor warps once. Explicit `null` and non-boolean values are rejected, and a legacy document that contains either key is rejected.

This is a partial implementation. The CLI exposes 133 one-shot actions and `restore`, which only works from a running listener session. The [action map](PARITY.md#action-name-map) distinguishes implemented placements, partial behavior, and absent actions. Native Accessibility, hotkey-conflict, and multi-display checks remain unperformed; pure Go tests do not validate those operating-system behaviors.

Upstream Rectangle preferences are inventoried in [`docs/preference-inventory.tsv`](docs/preference-inventory.tsv); upstream preferences not listed there as `supported` are not read by this tool.

## Importing and exporting a Rectangle configuration

### Importing

`rectanglego import-rectangle-config RectangleConfig.json` reads a configuration exported from Rectangle and prints the equivalent versioned settings document to stdout. It only reads the input file: it does not write any settings file, touch Accessibility, register shortcuts, or change Rectangle. To use the result, redirect stdout to a file and pass that file to `--config`:

```sh
rectanglego import-rectangle-config RectangleConfig.json > settings.json
rectanglego listen --config settings.json
```

One line per item is printed to stderr as `kind: key: message`:

- `imported`: the value now in the document.
- `skipped`: a value this project cannot represent or that fails its validation; this project's default applies.
- `unsupported`: a preference or action with no equivalent here yet, such as pending multi-window, todo, or stack actions. `alternateDefaultShortcuts` is not imported because the explicit shortcuts are imported instead.
- `warning`: something to check, such as an ignored modifier bit, a missing `bundleId` of `com.knollsoft.Rectangle`, or several actions that share one chord and became an action cycle in the order of `rectanglego actions`.

If the export has no `subsequentExecutionMode`, the importer writes `resize`, which is Rectangle's default, rather than this project's default of `none`, and prints a warning. Shortcuts unbound in Rectangle (`keyCode` -1) are omitted. A `selectedCycleSizes` value is imported only when `cycleSizesIsChanged` is true. The input is read up to 1 MiB, and malformed input fails without printing a document. Rectangle's URL-scheme actions are not implemented.

### Exporting

`rectanglego export-rectangle-config [--config settings.json]` prints this project's settings as a Rectangle `RectangleConfig.json` document to stdout. Without `--config` it exports this project's defaults. It only prints: it writes no file, does not touch Accessibility, displays, or registered shortcuts, and does not change Rectangle. To use the result, redirect stdout to a file that Rectangle can load:

```sh
rectanglego export-rectangle-config --config settings.json > RectangleConfig.json
```

The export contains every supported and partial preference that the importer reads, and every bound shortcut:

- A shortcut is written for each action in the resolved shortcut list. Actions that share one chord are written with that chord, which Rectangle treats as an action cycle. `shortcutPreset` is not written, because Rectangle has no preset; its resolved list is written instead, and a warning names the preset.
- Unbound actions are omitted. Rectangle unbinds any action that is missing from a file it loads, so an action unbound here stays unbound there.
- `selectedCycleSizes` is always written. `cycleSizesIsChanged` is true only when the bitmask differs from this project's default of 7 (half, two-thirds and one-third). This project cannot tell an explicit default from an absent value, so a default bitmask is written with `cycleSizesIsChanged` false. When the export is imported again, the importer reports that bitmask as skipped. The value is the default either way.
- `version` is the constant string `"0"`, not a Rectangle build number. Rectangle decodes the member as a string but does not interpret it on load.

The document has sorted keys, two-space indentation and a trailing newline, so identical settings give identical bytes. One line per item is printed to stderr as `kind: key: message`, using the `warning` and `skipped` kinds. A duplicate action keeps its first binding and gets a `warning`. A malformed or invalid settings file fails without printing a document. Rectangle's URL-scheme actions are covered in [Running an action from a URL](#running-an-action-from-a-url).

## Running an action from a URL

`rectanglego open-url <url> [--config settings.json]` parses a Rectangle-style action URL and runs the action it names:

```sh
rectanglego open-url 'rectangle://execute-action?name=left-half'
rectanglego open-url 'rectangle://execute-action?name=max' --config settings.json
```

The only accepted form is `rectangle://execute-action?name=<name>`. The scheme and host are case-insensitive, the path must be empty or `/`, and the first `name` parameter is used; other parameters are ignored. The name is one of this project's kebab-case action names or aliases, such as `left-half` or `max`, and it is only looked up in the action list. A URL with a port, user information, a fragment, a path, a malformed query, an unknown name, or more than 2048 bytes is rejected with an error, and nothing runs.

The command behaves like `rectanglego <name> [--config settings.json]`: it loads the same settings, uses the same placement code, and reports the same errors. It has no placement history, so `repeat` cycles and `restore` do not apply to URL actions. `restore` reports the same "requires a running listener session" error as the one-shot command.

Out of scope for now:

- Registering the `rectangle://` scheme with macOS needs an app bundle ([#17](https://github.com/amammay/gowindowmanager/issues/17)). Nothing here makes macOS open these URLs.
- Delivering URL actions to a running `listen` session is not implemented, so URL-dispatched actions do not share its history.
- The `execute-task` URLs (`ignore-app` and `unignore-app`) are rejected.

## Native validation

Native Accessibility placement, permission transitions, negative-origin display behavior, and Carbon conflict handling are not covered by CI. Their opt-in macOS test matrix is in [`docs/native-validation.md`](docs/native-validation.md); all live cases remain pending until someone records results there. Automated Go tests cover pure geometry, JSON validation, and fake listener-session history only. See [PARITY.md](PARITY.md) for scope and validation status. Rectangle-derived layout and transfer algorithms retain the upstream MIT notices in [RECTANGLE-LICENSE.txt](RECTANGLE-LICENSE.txt).
