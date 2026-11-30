package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// presentationEntries is the part of the sent menu that presentMenu reads the
// Ignore and Use as Todo App title templates from.
func presentationEntries() []menuEntry {
	return []menuEntry{
		{Kind: menuEntryItem, Tag: menuTagIgnoreApp, Title: "Ignore frontmost.app"},
		{Kind: menuEntryItem, Tag: menuTagUseTodoApp, Title: "Use frontmost.app as Todo App"},
	}
}

// presentationState is a configured listener with Todo on and shortcuts active.
func presentationState() menuBarState {
	return menuBarState{
		TodoEnabled:        true,
		TodoApplication:    "com.todo",
		HasConfig:          true,
		ShowKeyEquivalents: true,
	}
}

// presentationInput is the root menu for a focused window in bundleID.
func presentationInput(bundleID string) menuOpenInput {
	return menuOpenInput{
		Root:              true,
		Focused:           true,
		FocusedWindowID:   7,
		BundleID:          bundleID,
		BundleIDAvailable: bundleID != "",
		AppName:           "Example",
		ScreenCount:       2,
	}
}

// presentationItem is the presented item with tag.
func presentationItem(t *testing.T, p menuPresentation, tag int) menuItemState {
	t.Helper()
	for _, item := range p.Items {
		if item.Tag == tag {
			return item
		}
	}
	require.FailNowf(t, "test failure", "no presented item with tag %d", tag)
	return menuItemState{}
}

func TestPresentMenuActionsFollowFocusAndScreens(t *testing.T) {
	state := presentationState()
	cases := []struct {
		name             string
		input            menuOpenInput
		actionEnabled    bool
		hideDisplayMoves bool
	}{
		{"two displays focused", presentationInput("com.example.app"), true, false},
		{"one display", func() menuOpenInput { in := presentationInput("com.example.app"); in.ScreenCount = 1; return in }(), true, true},
		{"no screen", func() menuOpenInput { in := presentationInput("com.example.app"); in.ScreenCount = 0; return in }(), true, true},
		{"no focused window", func() menuOpenInput { in := presentationInput("com.example.app"); in.Focused = false; return in }(), false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := presentMenu(presentationEntries(), state, tc.input)
			require.Falsef(t, p.ActionEnabled != tc.actionEnabled || p.HideDisplayMoves != tc.hideDisplayMoves, "presentation = %+v; want actionEnabled=%v hideDisplayMoves=%v", p, tc.actionEnabled, tc.hideDisplayMoves)
			require.True(t, p.ShowKeyEquivalents, "key equivalents hidden while the shortcuts are active")
		})
	}

	combined := state
	combined.CombinedDisplay = true
	{
		p := presentMenu(presentationEntries(), combined, presentationInput("com.example.app"))
		require.True(t, p.HideDisplayMoves, "display moves shown in combined display mode")
	}
	paused := state
	paused.ShowKeyEquivalents = false
	{
		p := presentMenu(presentationEntries(), paused, presentationInput("com.example.app"))
		require.False(t, p.ShowKeyEquivalents, "key equivalents shown while the shortcuts are paused")
	}
}

func TestPresentMenuSubmenuHasNoFixedItems(t *testing.T) {
	present := presentMenu(presentationEntries(), presentationState(), menuOpenInput{Root: false, Focused: true, ScreenCount: 2})
	require.Lenf(t, present.Items, 0, "submenu presentation carried %d fixed items", len(present.Items))
	require.True(t, present.ActionEnabled, "submenu actions disabled with a focused window")
}

func TestPresentMenuFrontmostApplicationItems(t *testing.T) {
	state := presentationState()
	app := presentationInput("com.example.app")
	p := presentMenu(presentationEntries(), state, app)
	ignore := presentationItem(t, p, menuTagIgnoreApp)
	require.Falsef(t, ignore.Hidden || !ignore.Enabled || ignore.State != 0 || ignore.Title != "Ignore Example", "Ignore item = %+v", ignore)
	require.Falsef(t, ignore.BundleID != "com.example.app" || !ignore.HasBundleID, "Ignore item does not name the application: %+v", ignore)
	require.False(t, presentationItem(t, p, menuTagSeparatorIgnore).Hidden, "the Ignore separator is hidden with an application")
	use := presentationItem(t, p, menuTagUseTodoApp)
	require.Falsef(t, use.Hidden || !use.Enabled || use.Title != "Use Example as Todo App", "Use as Todo App item = %+v", use)

	// Without an application the two items are hidden and the separator with them.
	desktop := menuOpenInput{Root: true, Focused: true, ScreenCount: 2}
	p = presentMenu(presentationEntries(), state, desktop)
	require.Falsef(t, !presentationItem(t, p, menuTagIgnoreApp).Hidden || !presentationItem(t, p, menuTagSeparatorIgnore).Hidden || !presentationItem(t, p, menuTagUseTodoApp).Hidden, "frontmost items shown without an application: %+v", p.Items)

	// Without a configuration file both items cannot write, so they are disabled.
	unconfigured := state
	unconfigured.HasConfig = false
	p = presentMenu(presentationEntries(), unconfigured, app)
	require.Falsef(t, presentationItem(t, p, menuTagIgnoreApp).Enabled || presentationItem(t, p, menuTagUseTodoApp).Enabled, "configuration items enabled without --config: %+v", p.Items)
}

func TestPresentMenuIgnoreItemFollowsDisabledApps(t *testing.T) {
	state := presentationState()
	state.DisabledApps = []string{"com.example.app", "com.other"}
	{
		item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("com.example.app")), menuTagIgnoreApp)
		require.Equalf(t, 1, item.State, "Ignore item state = %d; want checked for a disabled application", item.State)
	}
	{
		item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("com.third")), menuTagIgnoreApp)
		require.Equalf(t, 0, item.State, "Ignore item state = %d; want unchecked for an enabled application", item.State)
	}
}

func TestPresentMenuTitlesFallBackToTheBundleIdentifier(t *testing.T) {
	input := presentationInput("com.example.app")
	input.AppName = ""
	p := presentMenu(presentationEntries(), presentationState(), input)
	{
		title := presentationItem(t, p, menuTagIgnoreApp).Title
		require.Equalf(t, string("Ignore com.example.app"), title, "Ignore title = %q", title)
	}

	// An empty name leaves no placeholder behind, and the trimmed result has no
	// trailing space when the template ends with the placeholder.
	empty := menuOpenInput{Root: true, Focused: true, BundleIDAvailable: true, BundleID: "", ScreenCount: 2}
	entries := []menuEntry{{Kind: menuEntryItem, Tag: menuTagIgnoreApp, Title: "Ignore frontmost.app"}}
	{
		title := presentationItem(t, presentMenu(entries, presentationState(), empty), menuTagIgnoreApp).Title
		require.Equalf(t, string("Ignore"), title, "Ignore title with an empty name = %q; want it trimmed", title)
	}
}

func TestPresentMenuTodoItemsFollowTodoMode(t *testing.T) {
	input := presentationInput("com.example.app")
	on := presentMenu(presentationEntries(), presentationState(), input)
	{
		item := presentationItem(t, on, menuTagTodoMode)
		require.Falsef(t, item.Hidden || item.State != 0, "Todo Mode item while Todo mode is off = %+v", item)
	}
	{
		item := presentationItem(t, on, menuTagReflowTodo)
		require.False(t, item.Hidden, "Reflow Todo hidden while todo is on")
	}

	todoOn := presentationState()
	todoOn.TodoMode = true
	{
		item := presentationItem(t, presentMenu(presentationEntries(), todoOn, input), menuTagTodoMode)
		require.Equalf(t, 1, item.State, "Todo Mode item while Todo mode is on = %+v", item)
	}

	off := presentationState()
	off.TodoEnabled = false
	p := presentMenu(presentationEntries(), off, input)
	for _, tag := range []int{menuTagTodoMode, menuTagUseTodoApp, menuTagReflowTodo, menuTagSeparatorTodo} {
		require.Truef(t, presentationItem(t, p, tag).Hidden, "item %d shown while todo is off", tag)
	}
}

func TestPresentMenuTodoWindowItemSelectsTheFocusedWindow(t *testing.T) {
	state := presentationState()
	input := presentationInput("com.todo")
	input.FocusedWindowID = 9
	item := presentationItem(t, presentMenu(presentationEntries(), state, input), menuTagUseTodoWindow)
	require.Falsef(t, item.Hidden || !item.HasBundleID || item.WindowID != 9, "Todo window item = %+v; want it to offer window 9", item)

	{
		item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("com.other")), menuTagUseTodoWindow)
		require.True(t, item.Hidden, "Todo window item offered for an application that is not the Todo app")
	}
	{
		item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("")), menuTagUseTodoWindow)
		require.True(t, item.Hidden, "Todo window item offered without an application")
	}

	noFocus := presentationInput("com.todo")
	noFocus.Focused = false
	noFocus.FocusedWindowID = 0
	{
		item := presentationItem(t, presentMenu(presentationEntries(), state, noFocus), menuTagUseTodoWindow)
		require.True(t, item.Hidden, "Todo window item offered without a focused window")
	}

	// The window that is already the Todo window cannot be selected again.
	alreadySelected := presentationState()
	alreadySelected.TodoWindowID = 9
	same := presentationInput("com.todo")
	same.FocusedWindowID = 9
	{
		item := presentationItem(t, presentMenu(presentationEntries(), alreadySelected, same), menuTagUseTodoWindow)
		require.True(t, item.Hidden, "the focused Todo window is offered again")
	}
	different := presentationInput("com.todo")
	different.FocusedWindowID = 10
	{
		item := presentationItem(t, presentMenu(presentationEntries(), alreadySelected, different), menuTagUseTodoWindow)
		require.Falsef(t, item.Hidden || item.WindowID != 10, "a different Todo window is not offered: %+v", item)
	}

	todoOff := presentationState()
	todoOff.TodoEnabled = false
	{
		item := presentationItem(t, presentMenu(presentationEntries(), todoOff, input), menuTagUseTodoWindow)
		require.True(t, item.Hidden, "Todo window item offered while todo is off")
	}
}

func TestPresentMenuLaunchAtLoginFollowsTheAgent(t *testing.T) {
	state := presentationState()
	item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("com.example.app")), menuTagLaunchAtLogin)
	require.Falsef(t, !item.Enabled || item.State != 0, "Launch at Login item = %+v; want it enabled and unchecked", item)
	installed := presentationState()
	installed.LaunchAtLogin = true
	{
		item := presentationItem(t, presentMenu(presentationEntries(), installed, presentationInput("com.example.app")), menuTagLaunchAtLogin)
		require.Equalf(t, 1, item.State, "Launch at Login item = %+v; want it checked", item)
	}
	unconfigured := presentationState()
	unconfigured.HasConfig = false
	{
		item := presentationItem(t, presentMenu(presentationEntries(), unconfigured, presentationInput("com.example.app")), menuTagLaunchAtLogin)
		require.False(t, item.Enabled, "Launch at Login enabled without --config")
	}
}

// Upstream enables Reflow Todo only while Todo mode is on, and checks and
// disables Use as Todo App while the frontmost application already is the Todo app.
func TestPresentMenuTodoItemEnablement(t *testing.T) {
	input := presentationInput("com.example.app")
	state := presentationState()
	state.TodoApplication = "com.other.app"

	p := presentMenu(presentationEntries(), state, input)
	{
		item := presentationItem(t, p, menuTagReflowTodo)
		require.Falsef(t, item.Enabled, "Reflow Todo enabled while Todo mode is off: %+v", item)
	}
	{
		item := presentationItem(t, p, menuTagUseTodoApp)
		require.Falsef(t, !item.Enabled || item.State != 0, "Use as Todo App for another app = %+v", item)
	}

	state.TodoMode = true
	state.TodoApplication = "com.example.app"
	p = presentMenu(presentationEntries(), state, input)
	{
		item := presentationItem(t, p, menuTagReflowTodo)
		require.Truef(t, item.Enabled, "Reflow Todo disabled while Todo mode is on: %+v", item)
	}
	{
		item := presentationItem(t, p, menuTagUseTodoApp)
		require.Falsef(t, item.Enabled || item.State != 1, "Use as Todo App for the Todo app = %+v", item)
	}
}

// TestPresentMenuRootItemsSnapshot pins every root item in menu order, with its
// tag, visibility, enablement, check state and title, for a frontmost application
// that is not the Todo app, and for the Todo app with a selectable window.
func TestPresentMenuRootItemsSnapshot(t *testing.T) {
	entries := presentationEntries()

	other := presentMenu(entries, presentationState(), presentationInput("com.example.app"))
	require.Equal(t, menuPresentation{
		ActionEnabled:      true,
		ShowKeyEquivalents: true,
		Items: []menuItemState{
			{Tag: menuTagIgnoreApp, Enabled: true, State: 0, Title: "Ignore Example", HasTitle: true, BundleID: "com.example.app", HasBundleID: true},
			{Tag: menuTagSeparatorIgnore, Enabled: true, State: -1},
			{Tag: menuTagTodoMode, Enabled: true, State: 0},
			{Tag: menuTagUseTodoApp, Enabled: true, State: 0, Title: "Use Example as Todo App", HasTitle: true, BundleID: "com.example.app", HasBundleID: true},
			{Tag: menuTagUseTodoWindow, Hidden: true, Enabled: true, State: -1, BundleID: "com.example.app"},
			{Tag: menuTagReflowTodo, Enabled: false, State: -1},
			{Tag: menuTagSeparatorTodo, Enabled: true, State: -1},
			{Tag: menuTagLaunchAtLogin, Enabled: true, State: 0},
		},
	}, other)

	todoState := presentationState()
	todoState.TodoMode = true
	todoState.TodoApplication = "com.todo"
	todo := presentMenu(entries, todoState, presentationInput("com.todo"))
	require.Equal(t, menuPresentation{
		ActionEnabled:      true,
		ShowKeyEquivalents: true,
		Items: []menuItemState{
			{Tag: menuTagIgnoreApp, Enabled: true, State: 0, Title: "Ignore Example", HasTitle: true, BundleID: "com.todo", HasBundleID: true},
			{Tag: menuTagSeparatorIgnore, Enabled: true, State: -1},
			{Tag: menuTagTodoMode, Enabled: true, State: 1},
			{Tag: menuTagUseTodoApp, Enabled: false, State: 1, Title: "Use Example as Todo App", HasTitle: true, BundleID: "com.todo", HasBundleID: true},
			{Tag: menuTagUseTodoWindow, Enabled: true, State: -1, BundleID: "com.todo", HasBundleID: true, WindowID: 7},
			{Tag: menuTagReflowTodo, Enabled: true, State: -1},
			{Tag: menuTagSeparatorTodo, Enabled: true, State: -1},
			{Tag: menuTagLaunchAtLogin, Enabled: true, State: 0},
		},
	}, todo)
}
