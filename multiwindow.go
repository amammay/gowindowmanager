package main

import (
	"errors"
	"fmt"
)

type applicationWindowProvider interface {
	ApplicationWindows() ([]historyWindow, error)
}

// performTileActiveApp owns the focused identity and every enumerated handle.
// Enumeration is anchored to the focused window's process, and exclusions are
// evaluated before asking the native backend to enumerate child windows.
func performTileActiveApp(disabledApps []string, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), applied func(historyWindow, Rect)) error {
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
		return fmt.Errorf("tile-active-app requires focused application window enumeration")
	}
	displays, primary, err := getDisplays()
	if err != nil {
		return err
	}
	if len(displays) == 0 {
		return errNoDisplays
	}
	selectedDisplay := BestDisplay(focused.Frame(), displays, primary)
	windows, err := provider.ApplicationWindows()
	if err != nil {
		closeHistoryWindows(windows)
		return err
	}
	return tileApplicationWindows(windows, displays, primary, selectedDisplay, displays[selectedDisplay].Visible, applied)
}

// tileApplicationWindows preserves the native AX window-array order, filters
// windows to the selected display, plans one grid, then attempts every frame.
// It takes ownership of all handles, including windows filtered from the plan.
func tileApplicationWindows(windows []historyWindow, displays []Display, primary, selected int, bounds Rect, applied func(historyWindow, Rect)) error {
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
		return fmt.Errorf("tile-active-app found no eligible windows on the focused display")
	}
	frames, err := PlanWindowFrames(bounds, len(eligible))
	if err != nil {
		return err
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
		return fmt.Errorf("tile-active-app placement failures: %w", errors.Join(failures...))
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
