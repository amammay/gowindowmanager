package main

import (
	"errors"
	"fmt"
	"sort"
)

type applicationWindowProvider interface {
	ApplicationWindows() ([]historyWindow, error)
}

// allWindowsProvider enumerates the eligible windows of every regular running
// application. The result is stably sorted by process ID descending, which keeps
// each application's Accessibility order intact.
type allWindowsProvider interface {
	AllWindows() ([]historyWindow, error)
}

// raisableWindow is implemented by windows that can be raised within their
// application. cascade-all raises each window after placing it; a failed raise
// never fails the placement.
type raisableWindow interface {
	Raise() error
}

// defaultCascadeDelta is Rectangle's cascadeAllDeltaSize default, in points.
const defaultCascadeDelta = 30.0

// cascadeDelta maps the configured cascadeAllDeltaSize to the cascade offset.
// As upstream's FloatDefault, a stored 0 selects the default. Validation has
// already rejected negative and non-finite values.
func cascadeDelta(configured float64) float64 {
	if configured == 0 {
		return defaultCascadeDelta
	}
	return configured
}

// performMultiWindowAction routes the multi-window actions: tile-all and
// cascade-all use every regular application's windows, while the active-app
// actions use the focused application only.
func performMultiWindowAction(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
	switch action {
	case "tile-all", "cascade-all":
		return performAllWindowsMultiWindow(action, disabledApps, cascadeDelta, gaps, open, getDisplays, applied)
	default:
		return performActiveAppMultiWindow(action, disabledApps, cascadeDelta, gaps, open, getDisplays, applied)
	}
}

func performTileActiveApp(disabledApps []string, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
	return performActiveAppMultiWindow("tile-active-app", disabledApps, defaultCascadeDelta, gaps, open, getDisplays, applied)
}

func tileApplicationWindows(windows []historyWindow, displays []Display, primary, selected int, bounds Rect, applied func(historyWindow, Rect)) error {
	return arrangeApplicationWindows("tile-active-app", windows, displays, primary, selected, bounds, defaultCascadeDelta, applied)
}

// performActiveAppMultiWindow owns the focused identity and every enumerated handle.
// Enumeration is anchored to the focused window's process, and exclusions are
// evaluated before asking the native backend to enumerate child windows.
// cascadeDelta is the cascade-active-app offset in points (see cascadeDelta).
// gaps insets each display's usable frame before the layout is planned.
func performActiveAppMultiWindow(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
	focused, err := open()
	if err != nil {
		return err
	}
	defer focused.Close()
	if err := checkApplicationAllowed(focused, disabledApps); err != nil {
		return err
	}
	provider, ok := focused.(applicationWindowProvider)
	if !ok {
		return fmt.Errorf("%s requires focused application window enumeration", action)
	}
	displays, primary, err := getDisplays()
	if err != nil {
		return err
	}
	displays = applyScreenEdgeGaps(displays, primary, gaps)
	if len(displays) == 0 {
		return errNoDisplays
	}
	selectedDisplay := BestDisplay(focused.Frame(), displays, primary)
	windows, err := provider.ApplicationWindows()
	if err != nil {
		closeHistoryWindows(windows)
		return err
	}
	return arrangeApplicationWindows(action, windows, displays, primary, selectedDisplay, displays[selectedDisplay].Visible, cascadeDelta, applied)
}

// performAllWindowsMultiWindow implements tile-all and cascade-all. The focused
// window identifies the display and is the only application whose exclusion
// applies; windows of other applications are not filtered by disabledApps.
// Enumeration is not limited to the focused application or to the current Space.
func performAllWindowsMultiWindow(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
	focused, err := open()
	if err != nil {
		return err
	}
	defer focused.Close()
	if err := checkApplicationAllowed(focused, disabledApps); err != nil {
		return err
	}
	provider, ok := focused.(allWindowsProvider)
	if !ok {
		return fmt.Errorf("%s requires all-application window enumeration", action)
	}
	displays, primary, err := getDisplays()
	if err != nil {
		return err
	}
	displays = applyScreenEdgeGaps(displays, primary, gaps)
	if len(displays) == 0 {
		return errNoDisplays
	}
	selectedDisplay := BestDisplay(focused.Frame(), displays, primary)
	windows, err := provider.AllWindows()
	if err != nil {
		closeHistoryWindows(windows)
		return err
	}
	return arrangeApplicationWindows(action, windows, displays, primary, selectedDisplay, displays[selectedDisplay].Visible, cascadeDelta, applied)
}

// sortByPIDDescending stably orders items so that higher process IDs come first.
// Items with equal process IDs keep their relative order.
func sortByPIDDescending[T any](items []T, pid func(T) int) {
	sort.SliceStable(items, func(i, j int) bool { return pid(items[i]) > pid(items[j]) })
}

// arrangeApplicationWindows preserves native AX order while filtering to the
// selected display, then attempts every planned frame. It owns all handles.
// cascadeDelta is used only by the cascade actions.
func arrangeApplicationWindows(action string, windows []historyWindow, displays []Display, primary, selected int, bounds Rect, cascadeDelta float64, applied func(historyWindow, Rect)) error {
	defer closeHistoryWindows(windows)
	if len(displays) == 0 || selected < 0 || selected >= len(displays) {
		return errNoDisplays
	}
	eligible := make([]historyWindow, 0, len(windows))
	for _, window := range windows {
		if overlapArea(window.Frame(), displays[selected].Frame) > 0 && BestDisplay(window.Frame(), displays, primary) == selected {
			eligible = append(eligible, window)
		}
	}
	if len(eligible) == 0 {
		return fmt.Errorf("%s found no eligible windows on the focused display", action)
	}
	var frames []Rect
	var err error
	inputFrames := make([]Rect, len(eligible))
	for i, window := range eligible {
		inputFrames[i] = window.Frame()
	}
	switch action {
	case "tile-active-app", "tile-all":
		frames, err = PlanWindowFrames(bounds, len(eligible))
	case "cascade-active-app":
		frames, err = PlanCascadeActiveAppFrames(bounds, inputFrames, cascadeDelta)
	case "cascade-all":
		frames, err = PlanCascadeAllFrames(bounds, inputFrames, cascadeDelta)
	default:
		return fmt.Errorf("unsupported active-app arrangement: %s", action)
	}
	if err != nil {
		return err
	}
	// Cascade rotates the first window to the end, matching Rectangle's stack
	// policy. Carry handles in that same planned order for per-window effects.
	if action == "cascade-active-app" && len(eligible) > 1 {
		eligible = append(append([]historyWindow{}, eligible[1:]...), eligible[0])
	}
	var failures []error
	for i, window := range eligible {
		if err := window.Apply(frames[i]); err != nil {
			failures = append(failures, fmt.Errorf("window %d: %w", i+1, err))
			continue
		}
		if applied != nil {
			applied(window, frames[i])
		}
		if action == "cascade-all" {
			raiseWindow(window)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s placement failures: %w", action, errors.Join(failures...))
	}
	return nil
}

// raiseWindow raises a window that supports raising. The placement has already
// succeeded, so a raise failure is deliberately ignored.
func raiseWindow(window historyWindow) {
	if raiser, ok := window.(raisableWindow); ok {
		_ = raiser.Raise()
	}
}

func closeHistoryWindows(windows []historyWindow) {
	for _, window := range windows {
		if window != nil {
			window.Close()
		}
	}
}
