package main

import (
	"slices"
	"strings"
)

// Status menu presentation (upstream issue #17, AppDelegate.addWindowActionMenuItems
// and RectangleStatusItem.menuWillOpen). The menu opens modally, so the native side
// can only tell the moment of opening: the focused window, the frontmost
// application and the screen count. It passes that to presentMenu, which decides
// what the menu shows. The rules live here so they are covered by tests without a
// status item or a real menu.

// menuOpenInput is what the native menu read when it opened.
type menuOpenInput struct {
	// Root is true for the status item's own menu; a submenu is false.
	Root bool
	// Focused is whether the frontmost application has a focused window, and
	// FocusedWindowID is that window, or 0 when the application has none.
	Focused         bool
	FocusedWindowID uint32
	// BundleID is the frontmost application, which BundleIDAvailable reports.
	BundleID          string
	BundleIDAvailable bool
	// AppName is the frontmost application's display name, or empty when the
	// system has none.
	AppName string
	// ScreenCount is the number of connected displays.
	ScreenCount int
}

// menuItemState is how one fixed root item shows when the menu opens. State is
// -1 to keep the item's check state, 0 for off and 1 for on.
type menuItemState struct {
	Tag         int
	Hidden      bool
	Enabled     bool
	State       int
	Title       string
	HasTitle    bool
	BundleID    string
	HasBundleID bool
	WindowID    uint32
}

// menuPresentation is what the opened menu applies. The action items take
// ActionEnabled and show their key equivalents when ShowKeyEquivalents is true.
// Items is the fixed root items, in menu order, and is empty for a submenu.
type menuPresentation struct {
	ActionEnabled      bool
	HideDisplayMoves   bool
	ShowKeyEquivalents bool
	Items              []menuItemState
}

// presentMenu decides what the opened menu shows for input. Action items are
// enabled only while the frontmost application has a focused window, as upstream's
// updateWindowActionMenuItems does, and the display moves are hidden on one display
// or in combined display mode. The root menu's Ignore, Todo and Launch at Login
// items follow the settings and the frontmost application.
func presentMenu(entries []menuEntry, state menuBarState, input menuOpenInput) menuPresentation {
	presentation := menuPresentation{
		ActionEnabled:      input.Focused,
		HideDisplayMoves:   input.ScreenCount <= 1 || state.CombinedDisplay,
		ShowKeyEquivalents: state.ShowKeyEquivalents,
	}
	if !input.Root {
		return presentation
	}
	name := input.AppName
	if name == "" {
		name = input.BundleID
	}
	ignored := input.BundleIDAvailable && slices.Contains(state.DisabledApps, input.BundleID)
	// The Todo window item names the frontmost application's focused window when
	// that window is not the Todo window and the application is the Todo app.
	canSelectWindow := state.TodoEnabled && input.Focused && input.FocusedWindowID != 0 &&
		input.BundleIDAvailable && input.BundleID == state.TodoApplication &&
		input.FocusedWindowID != uint32(state.TodoWindowID)
	todoAppActive := input.BundleIDAvailable && input.BundleID == state.TodoApplication
	presentation.Items = []menuItemState{
		{
			Tag:         menuTagIgnoreApp,
			Hidden:      !input.BundleIDAvailable,
			Enabled:     state.HasConfig,
			State:       boolState(ignored),
			Title:       menuFrontmostTitle(menuEntryTitle(entries, menuTagIgnoreApp), name),
			HasTitle:    true,
			BundleID:    input.BundleID,
			HasBundleID: input.BundleIDAvailable,
		},
		{
			Tag:     menuTagSeparatorIgnore,
			Hidden:  !input.BundleIDAvailable,
			Enabled: true,
			State:   -1,
		},
		{
			Tag:     menuTagTodoMode,
			Hidden:  !state.TodoEnabled,
			Enabled: true,
			State:   boolState(state.TodoMode),
		},
		{
			Tag:    menuTagUseTodoApp,
			Hidden: !state.TodoEnabled || !input.BundleIDAvailable,
			// As upstream's updateTodoModeMenuItems, the item is checked and
			// disabled while the frontmost application already is the Todo app.
			Enabled:     state.HasConfig && !todoAppActive,
			State:       boolState(todoAppActive),
			Title:       menuFrontmostTitle(menuEntryTitle(entries, menuTagUseTodoApp), name),
			HasTitle:    true,
			BundleID:    input.BundleID,
			HasBundleID: input.BundleIDAvailable,
		},
		{
			Tag:         menuTagUseTodoWindow,
			Hidden:      !canSelectWindow,
			Enabled:     true,
			State:       -1,
			BundleID:    input.BundleID,
			HasBundleID: canSelectWindow,
			WindowID:    selectWindowID(canSelectWindow, input.FocusedWindowID),
		},
		{
			Tag:    menuTagReflowTodo,
			Hidden: !state.TodoEnabled,
			// Upstream enables Reflow Todo only while Todo mode is on.
			Enabled: state.TodoMode,
			State:   -1,
		},
		{
			Tag:     menuTagSeparatorTodo,
			Hidden:  !state.TodoEnabled,
			Enabled: true,
			State:   -1,
		},
		{
			Tag:     menuTagLaunchAtLogin,
			Enabled: state.HasConfig,
			State:   boolState(state.LaunchAtLogin),
		},
	}
	return presentation
}

// boolState is an item check state, which is 1 when on and 0 when off.
func boolState(on bool) int {
	if on {
		return 1
	}
	return 0
}

// selectWindowID is the window a selectable Todo window item names, or 0 when the
// item is hidden.
func selectWindowID(selectable bool, windowID uint32) uint32 {
	if !selectable {
		return 0
	}
	return windowID
}

// menuEntryTitle is the title of the entry with tag, or empty when the menu does
// not have it.
func menuEntryTitle(entries []menuEntry, tag int) string {
	for _, entry := range entries {
		if entry.Kind == menuEntryItem && entry.Tag == tag {
			return entry.Title
		}
	}
	return ""
}

// menuFrontmostTitle fills the frontmost.app placeholder of a localized title with
// the application's name, as upstream's AppDelegate does. The result is trimmed, so
// an empty name leaves no placeholder behind.
func menuFrontmostTitle(template, name string) string {
	return strings.TrimSpace(strings.ReplaceAll(template, "frontmost.app", name))
}
