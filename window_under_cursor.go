package main

// This file ports upstream AccessibilityElement.getWindowElementUnderCursor, which
// finds the window a mouse-down or a mouse-button press acted on. The decision
// order and its filters are upstream's; the lookups are injected through
// cursorWindowSource, so the order is tested with fakes and the natives are
// implemented in native_darwin.m.
//
// The Stage Manager branch of upstream (dragFromStage) is ported in
// infoWindowUnderCursor: when the window the window server reports is in a Stage
// Manager strip group, the group's first window is used, as upstream's
// StageWindowAccessibilityElement does. The strip is read through the optional
// stageGroupSource of the cursor source, so fakes need not implement it.
//
// All points and frames are in the flipped, top-left-origin space of the display
// frames, as the window server and Accessibility report bounds in that space.

// cursorLookupOptions are the settings the lookup reads.
type cursorLookupOptions struct {
	// SystemWideMouseDown is systemWideMouseDown. Nil means not set, as upstream's
	// OptionalBoolDefault notSet state: the frontmost application then decides,
	// through SystemWideMouseDownApps.
	SystemWideMouseDown *bool
	// SystemWideMouseDownApps are the bundle identifiers that select the
	// system-wide lookup when SystemWideMouseDown is not set.
	SystemWideMouseDownApps []string
	// DragFromStage is dragFromStage: a window that the window server reports in a
	// Stage Manager strip group is replaced by the group's first window.
	DragFromStage bool
}

// cursorLookupOptionsFor returns the lookup settings of s. The app list is copied.
func cursorLookupOptionsFor(s SettingsSnapshot) cursorLookupOptions {
	opts := cursorLookupOptions{SystemWideMouseDownApps: append([]string{}, s.SystemWideMouseDownApps...), DragFromStage: s.DragFromStage}
	if s.SystemWideMouseDown != nil {
		value := *s.SystemWideMouseDown
		opts.SystemWideMouseDown = &value
	}
	return opts
}

// cursorWindowInfo is one entry of the window server's on-screen list.
type cursorWindowInfo struct {
	ID        uint32
	PID       int
	Level     int
	Alpha     float64
	OwnerName string
	Frame     Rect
}

// cursorWindow is one window that a lookup found. ID is its CGWindowID, 0 when
// macOS does not vend one. Window is a retained handle, which the holder closes.
type cursorWindow struct {
	ID     uint32
	PID    int
	Frame  Rect
	Window historyWindow
}

// cursorWindowSource is the lookup's native surface. Every window it returns
// carries a handle that the caller owns.
type cursorWindowSource interface {
	// FrontmostBundleID is the bundle identifier of the frontmost application.
	FrontmostBundleID() (string, bool)
	// FrontmostPID is the process identifier of the frontmost application.
	FrontmostPID() (int, bool)
	// WindowList is the on-screen window list in stacking order, front first. A
	// non-zero windowID lists only that window.
	WindowList(windowID uint32) []cursorWindowInfo
	// OwnWindowIDs are the window numbers of this process's overlays, which a
	// lookup never selects.
	OwnWindowIDs() []uint32
	// ElementWindow is the window whose Accessibility element is at the point.
	ElementWindow(at Point) (cursorWindow, bool)
	// AppWindows are the Accessibility windows of a process.
	AppWindows(pid int) []cursorWindow
}

// windowUnderCursor returns the window at the point, as upstream's
// getWindowElementUnderCursor does, and reports false when there is none. A
// non-zero eventWindowID is the window the mouse event targets: a match is needed
// wherever upstream compares the window identifier. The returned handle belongs to
// the caller, which closes it. Every other handle the lookup retained is closed.
func windowUnderCursor(src cursorWindowSource, opts cursorLookupOptions, at Point, eventWindowID uint32) (historyWindow, bool) {
	systemWideFirst := systemWideMouseDownFirst(src, opts)
	if systemWideFirst {
		if w, ok := elementWindowUnderCursor(src, at, eventWindowID); ok {
			return w.Window, true
		}
	}
	if w, ok := infoWindowUnderCursor(src, at, eventWindowID, opts.DragFromStage); ok {
		return w.Window, true
	}
	if !systemWideFirst {
		if w, ok := elementWindowUnderCursor(src, at, eventWindowID); ok {
			return w.Window, true
		}
	}
	if w, ok := frontWindowUnderCursor(src, at, eventWindowID); ok {
		return w.Window, true
	}
	return nil, false
}

// systemWideMouseDownFirst is upstream's systemWideFirst: an explicit setting
// wins, and when the setting is not set the frontmost application decides.
func systemWideMouseDownFirst(src cursorWindowSource, opts cursorLookupOptions) bool {
	if opts.SystemWideMouseDown != nil {
		return *opts.SystemWideMouseDown
	}
	bundleID, ok := src.FrontmostBundleID()
	return ok && containsBundleID(opts.SystemWideMouseDownApps, bundleID)
}

// elementWindowUnderCursor is the window whose Accessibility element is at the
// point, accepted when no event window is named or when it is that window.
func elementWindowUnderCursor(src cursorWindowSource, at Point, eventWindowID uint32) (cursorWindow, bool) {
	w, ok := src.ElementWindow(at)
	if !ok {
		return cursorWindow{}, false
	}
	if eventWindowID == 0 || w.ID == eventWindowID {
		return w, true
	}
	closeCursorWindow(w)
	return cursorWindow{}, false
}

// infoWindowUnderCursor is the window the window server reports under the point,
// resolved to an Accessibility window of its process by identifier, or, when no
// event window is named, by exact frame.
//
// With dragFromStage a window in a Stage Manager strip group gives way to the
// group's first window, when that is another window that can be found; upstream
// falls through to the window itself otherwise.
func infoWindowUnderCursor(src cursorWindowSource, at Point, eventWindowID uint32, dragFromStage bool) (cursorWindow, bool) {
	info, ok := windowInfoUnderCursor(at, src.WindowList(eventWindowID), eventWindowID, src.OwnWindowIDs())
	if !ok {
		return cursorWindow{}, false
	}
	if dragFromStage {
		if w, ok := stageGroupWindow(src, info.ID); ok {
			return w, true
		}
	}
	windows := src.AppWindows(info.PID)
	keep := indexCursorWindow(windows, func(w cursorWindow) bool { return info.ID != 0 && w.ID == info.ID })
	if keep < 0 && eventWindowID == 0 {
		keep = indexCursorWindow(windows, func(w cursorWindow) bool { return w.Frame == info.Frame })
	}
	return keepCursorWindow(windows, keep)
}

// windowInfoUnderCursor is the first window of the list, front first, that is at
// the stacking level below Notification Center, is not transparent, is not one of
// the ignored windows or the Dock or WindowManager process, and is the event window
// when one is named or contains the point otherwise.
func windowInfoUnderCursor(at Point, windows []cursorWindowInfo, eventWindowID uint32, ignored []uint32) (cursorWindowInfo, bool) {
	for _, w := range windows {
		if w.Level >= 21 || !(w.Alpha > 0) {
			continue
		}
		if w.OwnerName == "Dock" || w.OwnerName == "WindowManager" {
			continue
		}
		if containsWindowID(ignored, w.ID) {
			continue
		}
		if eventWindowID != 0 {
			if w.ID != eventWindowID {
				continue
			}
		} else if !rectContainsCursorPoint(w.Frame, at) {
			continue
		}
		return w, true
	}
	return cursorWindowInfo{}, false
}

// frontWindowUnderCursor is the last resort, for when the window server does not
// vend the window: the frontmost application's Accessibility windows. An event
// window selects its window alone. Otherwise the smallest window that contains the
// point wins, and the first of equal area.
func frontWindowUnderCursor(src cursorWindowSource, at Point, eventWindowID uint32) (cursorWindow, bool) {
	pid, ok := src.FrontmostPID()
	if !ok {
		return cursorWindow{}, false
	}
	windows := src.AppWindows(pid)
	if eventWindowID != 0 {
		return keepCursorWindow(windows, indexCursorWindow(windows, func(w cursorWindow) bool { return w.ID == eventWindowID }))
	}
	keep := -1
	var keepArea float64
	for i, w := range windows {
		if !rectContainsCursorPoint(w.Frame, at) {
			continue
		}
		area := w.Frame.Width * w.Frame.Height
		if keep < 0 || area < keepArea {
			keep, keepArea = i, area
		}
	}
	return keepCursorWindow(windows, keep)
}

// rectContainsCursorPoint is CGRect.contains: the minimum edges are inside and the
// maximum edges are outside, so an empty rectangle contains nothing.
func rectContainsCursorPoint(r Rect, p Point) bool {
	return p.X >= r.X && p.X < r.X+r.Width && p.Y >= r.Y && p.Y < r.Y+r.Height
}

// indexCursorWindow is the index of the first window that matches, or -1.
func indexCursorWindow(windows []cursorWindow, match func(cursorWindow) bool) int {
	for i, w := range windows {
		if match(w) {
			return i
		}
	}
	return -1
}

// keepCursorWindow returns windows[keep] and closes the handles of the others. A
// keep of -1 closes them all and reports false.
func keepCursorWindow(windows []cursorWindow, keep int) (cursorWindow, bool) {
	for i := range windows {
		if i != keep {
			closeCursorWindow(windows[i])
		}
	}
	if keep < 0 {
		return cursorWindow{}, false
	}
	return windows[keep], true
}

// closeCursorWindow releases a window's handle when it has one.
func closeCursorWindow(w cursorWindow) {
	if w.Window != nil {
		w.Window.Close()
	}
}

// stageGroupSource is the optional Stage Manager surface of a cursor source: the
// identifiers of the strip group that holds a window, and false when there is none.
type stageGroupSource interface {
	StageGroup(id uint32) ([]uint32, bool)
}

// stageGroupWindow is upstream's dragFromStage branch: the first window of the Stage
// Manager group that holds the window id, found among the Accessibility windows of
// its process. It reports false, and closes nothing it did not return, when the
// window is in no group, is the group's first window, or cannot be found.
func stageGroupWindow(src cursorWindowSource, id uint32) (cursorWindow, bool) {
	stage, ok := src.(stageGroupSource)
	if !ok {
		return cursorWindow{}, false
	}
	group, ok := stage.StageGroup(id)
	if !ok || len(group) == 0 || group[0] == id {
		return cursorWindow{}, false
	}
	first := group[0]
	listed := src.WindowList(first)
	if len(listed) == 0 {
		return cursorWindow{}, false
	}
	windows := src.AppWindows(listed[0].PID)
	return keepCursorWindow(windows, indexCursorWindow(windows, func(w cursorWindow) bool { return w.ID == first }))
}

func containsWindowID(ids []uint32, id uint32) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}
