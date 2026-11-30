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

// Item check states. menuItemStateKeep leaves the item's check state as it is.
const (
	menuItemStateKeep = -1
	menuItemStateOff  = 0
	menuItemStateOn   = 1
)

// menuItemState is how one fixed root item shows when the menu opens. State is
// menuItemStateKeep, menuItemStateOff or menuItemStateOn.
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
	if input.Root {
		presentation.Items = presentRootItems(entries, state, input)
	}
	return presentation
}

// presentRootItems is the root menu's fixed items in menu order: the Ignore
// section, the Todo section, then Launch at Login.
func presentRootItems(entries []menuEntry, state menuBarState, input menuOpenInput) []menuItemState {
	items := presentIgnoreSection(entries, state, input)
	items = append(items, presentTodoSection(entries, state, input)...)
	return append(items, presentLaunchAtLoginItem(state))
}

// presentIgnoreSection is the Ignore item, checked while the frontmost application
// is in the disabled list, and the separator after it. Both are hidden when the
// frontmost application is unknown.
func presentIgnoreSection(entries []menuEntry, state menuBarState, input menuOpenInput) []menuItemState {
	ignored := input.BundleIDAvailable && slices.Contains(state.DisabledApps, input.BundleID)
	return []menuItemState{
		{
			Tag:         menuTagIgnoreApp,
			Hidden:      !input.BundleIDAvailable,
			Enabled:     state.HasConfig,
			State:       boolState(ignored),
			Title:       menuFrontmostTitle(menuEntryTitle(entries, menuTagIgnoreApp), menuFrontmostName(input)),
			HasTitle:    true,
			BundleID:    input.BundleID,
			HasBundleID: input.BundleIDAvailable,
		},
		{
			Tag:     menuTagSeparatorIgnore,
			Hidden:  !input.BundleIDAvailable,
			Enabled: true,
			State:   menuItemStateKeep,
		},
	}
}

// presentTodoSection is the Todo items, from Todo mode to the separator after
// Reflow Todo. The Todo items are hidden while Todo is off.
func presentTodoSection(entries []menuEntry, state menuBarState, input menuOpenInput) []menuItemState {
	todoAppActive := input.BundleIDAvailable && input.BundleID == state.TodoApplication
	canSelectWindow := selectableTodoWindow(state, input)
	return []menuItemState{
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
			Title:       menuFrontmostTitle(menuEntryTitle(entries, menuTagUseTodoApp), menuFrontmostName(input)),
			HasTitle:    true,
			BundleID:    input.BundleID,
			HasBundleID: input.BundleIDAvailable,
		},
		{
			Tag:         menuTagUseTodoWindow,
			Hidden:      !canSelectWindow,
			Enabled:     true,
			State:       menuItemStateKeep,
			BundleID:    input.BundleID,
			HasBundleID: canSelectWindow,
			WindowID:    selectWindowID(canSelectWindow, input.FocusedWindowID),
		},
		{
			Tag:    menuTagReflowTodo,
			Hidden: !state.TodoEnabled,
			// Upstream enables Reflow Todo only while Todo mode is on.
			Enabled: state.TodoMode,
			State:   menuItemStateKeep,
		},
		{
			Tag:     menuTagSeparatorTodo,
			Hidden:  !state.TodoEnabled,
			Enabled: true,
			State:   menuItemStateKeep,
		},
	}
}

// selectableTodoWindow is whether the Use as Todo Window item can name the focused
// window: Todo is on, the frontmost application is the Todo app, and the focused
// window is not already the Todo window.
func selectableTodoWindow(state menuBarState, input menuOpenInput) bool {
	return state.TodoEnabled && input.Focused && input.FocusedWindowID != 0 &&
		input.BundleIDAvailable && input.BundleID == state.TodoApplication &&
		input.FocusedWindowID != uint32(state.TodoWindowID)
}

// presentLaunchAtLoginItem is the Launch at Login item, which is checked while
// launch at login is installed.
func presentLaunchAtLoginItem(state menuBarState) menuItemState {
	return menuItemState{
		Tag:     menuTagLaunchAtLogin,
		Enabled: state.HasConfig,
		State:   boolState(state.LaunchAtLogin),
	}
}

// menuFrontmostName is the name the frontmost placeholder of a title takes: the
// application's display name, or its bundle identifier when it has none.
func menuFrontmostName(input menuOpenInput) string {
	if input.AppName != "" {
		return input.AppName
	}
	return input.BundleID
}

// boolState is an item check state, which is menuItemStateOn when on and
// menuItemStateOff when off.
func boolState(on bool) int {
	if on {
		return menuItemStateOn
	}
	return menuItemStateOff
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
