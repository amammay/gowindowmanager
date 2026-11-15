# Rectangle parity tracker

Reference baseline: upstream Rectangle commit `875182d` (MIT; see `RECTANGLE-LICENSE.txt`). The upstream `WindowAction.active` catalogue contains 143 actions. This prototype intentionally implements a static subset.

| Area | Current scope | Status |
| --- | --- | --- |
| AX focused-window placement | One focused window; same handle read through verified apply | Partial; native manual validation pending |
| Static layouts | Halves, corners, thirds/fourths, named grid cells, vertical bands, center/max-height/almost-maximize and edge moves | Implemented in Go; pure geometry tests |
| Display transfer | Next/previous and display-one through display-nine; default top-to-bottom/left-to-right order; edge-preserving transfer | Implemented in Go; pure geometry tests; native multi-display validation pending |
| Global shortcuts | JSON-configurable key/modifier/action bindings in a foreground Carbon listener; default Control+Option+Left/Right/Return | Implemented; validation and fake lifecycle tests; native registration and conflict testing pending |
| Resize deltas and size changes | Larger/smaller, width/height changes, halve/double; defaults only | Implemented with 30-point steps, 5-point edge curtain, 25% minimums and bounded display placement; preference overrides pending |
| Restore, history, repeat modes | Session restore; repeated maximize restore; seven subsequent mode names with half/basic-corner behavior | Session restore and maximize restore implemented; all seven mode values accepted; documented half/basic-corner behavior implemented; broader thirds/fourths/multi-grid cycles pending |
| Custom shortcuts | User-configured keyboard shortcuts through `listen --config`; mouse shortcuts | Keyboard implemented; mouse pending |
| Snapping | Preview, unsnap, mouse zones | Pending |
| Window actions | Title-bar actions, green-button behavior, new-window placement | Pending |
| Multiple windows | Tile rows/columns/all, cascade, reverse-all, active-app arrangement | Pending |
| Stacking and overlays | Stack cycling, offsets, badges, HUD | Pending |
| Display environment | Gaps, split ratios, Dock/Stage handling, combined screens, Todo | Pending |
| Runtime and product | Animations, cooperative resize, menu/settings/onboarding, ignored apps, login item, URL/import-export, logging, updates, localization | Pending |

## Validation

Upstream's top-left and top-right third calculators can place a window outside the visible frame on portrait and square screens. This implementation keeps those rectangles inside the visible frame while retaining the requested corner and fraction.

Go unit tests cover deterministic layout and resize arithmetic, aliases, display ordering and transfer, shortcut and mode configuration validation, and fake session history including repeat sequences, external movement, failed applies, cleanup, and eviction. `go vet` and a macOS+cgo build cover compilation. Real AX placement, Carbon registration, Accessibility permissions, and multi-display behavior still require a manual macOS check; those actions have not been run as part of the safe checks.
