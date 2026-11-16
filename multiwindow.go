package main

import (
	"errors"
	"fmt"
)

type applicationWindowProvider interface {
	ApplicationWindows() ([]historyWindow, error)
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

// arrangeApplicationWindows preserves native AX order while filtering to the
// selected display, then attempts every planned frame. It owns all handles.
// cascadeDelta is used only by cascade-active-app.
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
	switch action {
	case "tile-active-app":
		frames, err = PlanWindowFrames(bounds, len(eligible))
	case "cascade-active-app":
		inputFrames := make([]Rect, len(eligible))
		for i, window := range eligible {
			inputFrames[i] = window.Frame()
		}
		frames, err = PlanCascadeActiveAppFrames(bounds, inputFrames, cascadeDelta)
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
		} else if applied != nil {
			applied(window, frames[i])
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s placement failures: %w", action, errors.Join(failures...))
	}
	return nil
}

func closeHistoryWindows(windows []historyWindow) {
	for _, window := range windows {
		if window != nil {
			window.Close()
		}
	}
}
