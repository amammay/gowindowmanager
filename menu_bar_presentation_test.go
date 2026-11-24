package main

import "testing"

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
	t.Fatalf("no presented item with tag %d", tag)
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
			if p.ActionEnabled != tc.actionEnabled || p.HideDisplayMoves != tc.hideDisplayMoves {
				t.Fatalf("presentation = %+v; want actionEnabled=%v hideDisplayMoves=%v", p, tc.actionEnabled, tc.hideDisplayMoves)
			}
			if !p.ShowKeyEquivalents {
				t.Fatal("key equivalents hidden while the shortcuts are active")
			}
		})
	}

	combined := state
	combined.CombinedDisplay = true
	if p := presentMenu(presentationEntries(), combined, presentationInput("com.example.app")); !p.HideDisplayMoves {
		t.Fatal("display moves shown in combined display mode")
	}
	paused := state
	paused.ShowKeyEquivalents = false
	if p := presentMenu(presentationEntries(), paused, presentationInput("com.example.app")); p.ShowKeyEquivalents {
		t.Fatal("key equivalents shown while the shortcuts are paused")
	}
}

func TestPresentMenuSubmenuHasNoFixedItems(t *testing.T) {
	present := presentMenu(presentationEntries(), presentationState(), menuOpenInput{Root: false, Focused: true, ScreenCount: 2})
	if len(present.Items) != 0 {
		t.Fatalf("submenu presentation carried %d fixed items", len(present.Items))
	}
	if !present.ActionEnabled {
		t.Fatal("submenu actions disabled with a focused window")
	}
}

func TestPresentMenuFrontmostApplicationItems(t *testing.T) {
	state := presentationState()
	app := presentationInput("com.example.app")
	p := presentMenu(presentationEntries(), state, app)
	ignore := presentationItem(t, p, menuTagIgnoreApp)
	if ignore.Hidden || !ignore.Enabled || ignore.State != 0 || ignore.Title != "Ignore Example" {
		t.Fatalf("Ignore item = %+v", ignore)
	}
	if ignore.BundleID != "com.example.app" || !ignore.HasBundleID {
		t.Fatalf("Ignore item does not name the application: %+v", ignore)
	}
	if presentationItem(t, p, menuTagSeparatorIgnore).Hidden {
		t.Fatal("the Ignore separator is hidden with an application")
	}
	use := presentationItem(t, p, menuTagUseTodoApp)
	if use.Hidden || !use.Enabled || use.Title != "Use Example as Todo App" {
		t.Fatalf("Use as Todo App item = %+v", use)
	}

	// Without an application the two items are hidden and the separator with them.
	desktop := menuOpenInput{Root: true, Focused: true, ScreenCount: 2}
	p = presentMenu(presentationEntries(), state, desktop)
	if !presentationItem(t, p, menuTagIgnoreApp).Hidden || !presentationItem(t, p, menuTagSeparatorIgnore).Hidden || !presentationItem(t, p, menuTagUseTodoApp).Hidden {
		t.Fatalf("frontmost items shown without an application: %+v", p.Items)
	}

	// Without a configuration file both items cannot write, so they are disabled.
	unconfigured := state
	unconfigured.HasConfig = false
	p = presentMenu(presentationEntries(), unconfigured, app)
	if presentationItem(t, p, menuTagIgnoreApp).Enabled || presentationItem(t, p, menuTagUseTodoApp).Enabled {
		t.Fatalf("configuration items enabled without --config: %+v", p.Items)
	}
}

func TestPresentMenuIgnoreItemFollowsDisabledApps(t *testing.T) {
	state := presentationState()
	state.DisabledApps = []string{"com.example.app", "com.other"}
	if item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("com.example.app")), menuTagIgnoreApp); item.State != 1 {
		t.Fatalf("Ignore item state = %d; want checked for a disabled application", item.State)
	}
	if item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("com.third")), menuTagIgnoreApp); item.State != 0 {
		t.Fatalf("Ignore item state = %d; want unchecked for an enabled application", item.State)
	}
}

func TestPresentMenuTitlesFallBackToTheBundleIdentifier(t *testing.T) {
	input := presentationInput("com.example.app")
	input.AppName = ""
	p := presentMenu(presentationEntries(), presentationState(), input)
	if title := presentationItem(t, p, menuTagIgnoreApp).Title; title != "Ignore com.example.app" {
		t.Fatalf("Ignore title = %q", title)
	}

	// An empty name leaves no placeholder behind, and the trimmed result has no
	// trailing space when the template ends with the placeholder.
	empty := menuOpenInput{Root: true, Focused: true, BundleIDAvailable: true, BundleID: "", ScreenCount: 2}
	entries := []menuEntry{{Kind: menuEntryItem, Tag: menuTagIgnoreApp, Title: "Ignore frontmost.app"}}
	if title := presentationItem(t, presentMenu(entries, presentationState(), empty), menuTagIgnoreApp).Title; title != "Ignore" {
		t.Fatalf("Ignore title with an empty name = %q; want it trimmed", title)
	}
}

func TestPresentMenuTodoItemsFollowTodoMode(t *testing.T) {
	input := presentationInput("com.example.app")
	on := presentMenu(presentationEntries(), presentationState(), input)
	if item := presentationItem(t, on, menuTagTodoMode); item.Hidden || item.State != 0 {
		t.Fatalf("Todo Mode item while Todo mode is off = %+v", item)
	}
	if item := presentationItem(t, on, menuTagReflowTodo); item.Hidden {
		t.Fatal("Reflow Todo hidden while todo is on")
	}

	todoOn := presentationState()
	todoOn.TodoMode = true
	if item := presentationItem(t, presentMenu(presentationEntries(), todoOn, input), menuTagTodoMode); item.State != 1 {
		t.Fatalf("Todo Mode item while Todo mode is on = %+v", item)
	}

	off := presentationState()
	off.TodoEnabled = false
	p := presentMenu(presentationEntries(), off, input)
	for _, tag := range []int{menuTagTodoMode, menuTagUseTodoApp, menuTagReflowTodo, menuTagSeparatorTodo} {
		if !presentationItem(t, p, tag).Hidden {
			t.Fatalf("item %d shown while todo is off", tag)
		}
	}
}

func TestPresentMenuTodoWindowItemSelectsTheFocusedWindow(t *testing.T) {
	state := presentationState()
	input := presentationInput("com.todo")
	input.FocusedWindowID = 9
	item := presentationItem(t, presentMenu(presentationEntries(), state, input), menuTagUseTodoWindow)
	if item.Hidden || !item.HasBundleID || item.WindowID != 9 {
		t.Fatalf("Todo window item = %+v; want it to offer window 9", item)
	}

	if item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("com.other")), menuTagUseTodoWindow); !item.Hidden {
		t.Fatal("Todo window item offered for an application that is not the Todo app")
	}
	if item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("")), menuTagUseTodoWindow); !item.Hidden {
		t.Fatal("Todo window item offered without an application")
	}

	noFocus := presentationInput("com.todo")
	noFocus.Focused = false
	noFocus.FocusedWindowID = 0
	if item := presentationItem(t, presentMenu(presentationEntries(), state, noFocus), menuTagUseTodoWindow); !item.Hidden {
		t.Fatal("Todo window item offered without a focused window")
	}

	// The window that is already the Todo window cannot be selected again.
	alreadySelected := presentationState()
	alreadySelected.TodoWindowID = 9
	same := presentationInput("com.todo")
	same.FocusedWindowID = 9
	if item := presentationItem(t, presentMenu(presentationEntries(), alreadySelected, same), menuTagUseTodoWindow); !item.Hidden {
		t.Fatal("the focused Todo window is offered again")
	}
	different := presentationInput("com.todo")
	different.FocusedWindowID = 10
	if item := presentationItem(t, presentMenu(presentationEntries(), alreadySelected, different), menuTagUseTodoWindow); item.Hidden || item.WindowID != 10 {
		t.Fatalf("a different Todo window is not offered: %+v", item)
	}

	todoOff := presentationState()
	todoOff.TodoEnabled = false
	if item := presentationItem(t, presentMenu(presentationEntries(), todoOff, input), menuTagUseTodoWindow); !item.Hidden {
		t.Fatal("Todo window item offered while todo is off")
	}
}

func TestPresentMenuLaunchAtLoginFollowsTheAgent(t *testing.T) {
	state := presentationState()
	item := presentationItem(t, presentMenu(presentationEntries(), state, presentationInput("com.example.app")), menuTagLaunchAtLogin)
	if !item.Enabled || item.State != 0 {
		t.Fatalf("Launch at Login item = %+v; want it enabled and unchecked", item)
	}
	installed := presentationState()
	installed.LaunchAtLogin = true
	if item := presentationItem(t, presentMenu(presentationEntries(), installed, presentationInput("com.example.app")), menuTagLaunchAtLogin); item.State != 1 {
		t.Fatalf("Launch at Login item = %+v; want it checked", item)
	}
	unconfigured := presentationState()
	unconfigured.HasConfig = false
	if item := presentationItem(t, presentMenu(presentationEntries(), unconfigured, presentationInput("com.example.app")), menuTagLaunchAtLogin); item.Enabled {
		t.Fatal("Launch at Login enabled without --config")
	}
}

// Upstream enables Reflow Todo only while Todo mode is on, and checks and
// disables Use as Todo App while the frontmost application already is the Todo app.
func TestPresentMenuTodoItemEnablement(t *testing.T) {
	input := presentationInput("com.example.app")
	state := presentationState()
	state.TodoApplication = "com.other.app"

	p := presentMenu(presentationEntries(), state, input)
	if item := presentationItem(t, p, menuTagReflowTodo); item.Enabled {
		t.Fatalf("Reflow Todo enabled while Todo mode is off: %+v", item)
	}
	if item := presentationItem(t, p, menuTagUseTodoApp); !item.Enabled || item.State != 0 {
		t.Fatalf("Use as Todo App for another app = %+v", item)
	}

	state.TodoMode = true
	state.TodoApplication = "com.example.app"
	p = presentMenu(presentationEntries(), state, input)
	if item := presentationItem(t, p, menuTagReflowTodo); !item.Enabled {
		t.Fatalf("Reflow Todo disabled while Todo mode is on: %+v", item)
	}
	if item := presentationItem(t, p, menuTagUseTodoApp); item.Enabled || item.State != 1 {
		t.Fatalf("Use as Todo App for the Todo app = %+v", item)
	}
}
