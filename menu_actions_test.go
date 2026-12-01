package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// describeWindowMenu renders a tree as one token per top-level entry: a title, "|"
// for a separator, and "[title: items]" for a submenu, with "h" after the title of a
// hidden submenu.
func describeWindowMenu(nodes []windowMenuNode) []string {
	var out []string
	for _, n := range nodes {
		switch n.kind {
		case windowMenuNodeItem:
			out = append(out, n.title)
		case windowMenuNodeSeparator:
			out = append(out, "|")
		case windowMenuNodeSubmenu:
			hidden := ""
			if n.hidden {
				hidden = "h"
			}
			var items []string
			for _, c := range n.items {
				items = append(items, c.title)
			}
			out = append(out, fmt.Sprintf("[%s%s: %s]", n.title, hidden, strings.Join(items, ", ")))
		}
	}
	return out
}

func TestBuildWindowActionMenuFlagCombinations(t *testing.T) {
	defaultGrouped := []string{
		"Left", "Right", "Center", "Top", "Bottom", "|",
		"Top Left", "Top Right", "Bottom Left", "Bottom Right", "|",
		"First Third", "Center Third", "Last Third", "First Two Thirds", "Center Two Thirds", "Last Two Thirds", "|",
		"Maximize", "Almost Maximize", "Maximize Height", "Make Larger", "Make Smaller", "Move to Center", "Restore", "|",
		"Next Display", "Previous Display", "|",
		"[Move to Edge: Move Left, Move Right, Move Up, Move Down]",
		"[Fourths: First Fourth, Second Fourth, Third Fourth, Last Fourth, First Three Fourths, Center Three Fourths, Last Three Fourths]",
		"[Sixths: Top Left Sixth, Top Center Sixth, Top Right Sixth, Bottom Left Sixth, Bottom Center Sixth, Bottom Right Sixth]",
		"[Eighthsh: Top Left 8th, Top Center Left 8th, Top Center Right 8th, Top Right 8th, Bottom Left 8th, Bottom Center Left 8th, Bottom Center Right 8th, Bottom Right 8th]",
		"[Ninthsh: Top Left Ninth, Top Center Ninth, Top Right Ninth, Middle Left Ninth, Middle Center Ninth, Middle Right Ninth, Bottom Left Ninth, Bottom Center Ninth, Bottom Right Ninth]",
		"[Twelfthsh: Top Left Twelfth, Top Center Left Twelfth, Top Center Right Twelfth, Top Right Twelfth, Middle Left Twelfth, Middle Center Left Twelfth, Middle Center Right Twelfth, Middle Right Twelfth, Bottom Left Twelfth, Bottom Center Left Twelfth, Bottom Center Right Twelfth, Bottom Right Twelfth]",
		"[Sixteenthsh: Top Left Sixteenth, Top Center Left Sixteenth, Top Center Right Sixteenth, Top Right Sixteenth, Upper Middle Left Sixteenth, Upper Middle Center Left Sixteenth, Upper Middle Center Right Sixteenth, Upper Middle Right Sixteenth, Lower Middle Left Sixteenth, Lower Middle Center Left Sixteenth, Lower Middle Center Right Sixteenth, Lower Middle Right Sixteenth, Bottom Left Sixteenth, Bottom Center Left Sixteenth, Bottom Center Right Sixteenth, Bottom Right Sixteenth]",
		"[Tilingh: Tile in Rows, Tile in Columns]",
		"|",
	}
	// Additional sizes shown: thirds and size become submenus, sorted by upstream
	// menuOrder, and the additional submenus are no longer hidden.
	additional := []string{
		"Left", "Right", "Center", "Top", "Bottom", "|",
		"Top Left", "Top Right", "Bottom Left", "Bottom Right", "|",
		"Maximize", "Move to Center", "Restore", "|",
		"Next Display", "Previous Display", "|",
		"[Size: Almost Maximize, Maximize Height, Make Larger, Make Smaller]",
		"[Move to Edge: Move Left, Move Right, Move Up, Move Down]",
		"[Thirds: First Third, Center Third, Last Third, First Two Thirds, Center Two Thirds, Last Two Thirds]",
		"[Fourths: First Fourth, Second Fourth, Third Fourth, Last Fourth, First Three Fourths, Center Three Fourths, Last Three Fourths]",
		"[Sixths: Top Left Sixth, Top Center Sixth, Top Right Sixth, Bottom Left Sixth, Bottom Center Sixth, Bottom Right Sixth]",
		"[Eighths: Top Left 8th, Top Center Left 8th, Top Center Right 8th, Top Right 8th, Bottom Left 8th, Bottom Center Left 8th, Bottom Center Right 8th, Bottom Right 8th]",
		"[Ninths: Top Left Ninth, Top Center Ninth, Top Right Ninth, Middle Left Ninth, Middle Center Ninth, Middle Right Ninth, Bottom Left Ninth, Bottom Center Ninth, Bottom Right Ninth]",
		"[Twelfths: Top Left Twelfth, Top Center Left Twelfth, Top Center Right Twelfth, Top Right Twelfth, Middle Left Twelfth, Middle Center Left Twelfth, Middle Center Right Twelfth, Middle Right Twelfth, Bottom Left Twelfth, Bottom Center Left Twelfth, Bottom Center Right Twelfth, Bottom Right Twelfth]",
		"[Sixteenths: Top Left Sixteenth, Top Center Left Sixteenth, Top Center Right Sixteenth, Top Right Sixteenth, Upper Middle Left Sixteenth, Upper Middle Center Left Sixteenth, Upper Middle Center Right Sixteenth, Upper Middle Right Sixteenth, Lower Middle Left Sixteenth, Lower Middle Center Left Sixteenth, Lower Middle Center Right Sixteenth, Lower Middle Right Sixteenth, Bottom Left Sixteenth, Bottom Center Left Sixteenth, Bottom Center Right Sixteenth, Bottom Right Sixteenth]",
		"[Tiling: Tile in Rows, Tile in Columns]",
		"|",
	}
	// Show all: every item is flat. Each first-in-group item has a separator, except
	// almost-maximize while the size items are flat.
	allFlat := func(showAdditional bool) []string {
		out := []string{
			"Left", "Right", "Center", "Top", "Bottom", "|",
			"Top Left", "Top Right", "Bottom Left", "Bottom Right", "|",
			"First Third", "Center Third", "Last Third", "First Two Thirds", "Center Two Thirds", "Last Two Thirds", "|",
			"Maximize",
		}
		if showAdditional {
			out = append(out, "|")
		}
		out = append(out,
			"Almost Maximize", "Maximize Height", "Make Larger", "Make Smaller", "Move to Center", "Restore", "|",
			"Next Display", "Previous Display", "|",
			"Move Left", "Move Right", "Move Up", "Move Down", "|",
			"First Fourth", "Second Fourth", "Third Fourth", "Last Fourth", "First Three Fourths", "Center Three Fourths", "Last Three Fourths", "|",
			"Top Left Sixth", "Top Center Sixth", "Top Right Sixth", "Bottom Left Sixth", "Bottom Center Sixth", "Bottom Right Sixth", "|",
			"Top Left 8th", "Top Center Left 8th", "Top Center Right 8th", "Top Right 8th", "Bottom Left 8th", "Bottom Center Left 8th", "Bottom Center Right 8th", "Bottom Right 8th", "|",
			"Top Left Ninth", "Top Center Ninth", "Top Right Ninth", "Middle Left Ninth", "Middle Center Ninth", "Middle Right Ninth", "Bottom Left Ninth", "Bottom Center Ninth", "Bottom Right Ninth", "|",
			"Top Left Twelfth", "Top Center Left Twelfth", "Top Center Right Twelfth", "Top Right Twelfth", "Middle Left Twelfth", "Middle Center Left Twelfth", "Middle Center Right Twelfth", "Middle Right Twelfth", "Bottom Left Twelfth", "Bottom Center Left Twelfth", "Bottom Center Right Twelfth", "Bottom Right Twelfth", "|",
			"Top Left Sixteenth", "Top Center Left Sixteenth", "Top Center Right Sixteenth", "Top Right Sixteenth", "Upper Middle Left Sixteenth", "Upper Middle Center Left Sixteenth", "Upper Middle Center Right Sixteenth", "Upper Middle Right Sixteenth", "Lower Middle Left Sixteenth", "Lower Middle Center Left Sixteenth", "Lower Middle Center Right Sixteenth", "Lower Middle Right Sixteenth", "Bottom Left Sixteenth", "Bottom Center Left Sixteenth", "Bottom Center Right Sixteenth", "Bottom Right Sixteenth", "|",
			"Tile in Rows", "Tile in Columns", "|",
		)
		return out
	}
	cases := []struct {
		name                    string
		showAdditional, showAll bool
		want                    []string
	}{
		{"grouped", false, false, defaultGrouped},
		{"additional", true, false, additional},
		{"all flat", false, true, allFlat(false)},
		{"all flat additional", true, true, allFlat(true)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := describeWindowMenu(buildWindowActionMenu(tc.showAdditional, tc.showAll))
			assert.Equalf(t, tc.want, got, "%s:\ngot  %q\nwant %q", tc.name, got, tc.want)
		})
	}
}

func TestBuildWindowActionMenuHidesAdditionalSubmenus(t *testing.T) {
	hidden := map[string]bool{}
	for _, n := range buildWindowActionMenu(false, false) {
		if n.kind == windowMenuNodeSubmenu {
			hidden[n.title] = n.hidden
		}
	}
	want := map[string]bool{"Move to Edge": false, "Fourths": false, "Sixths": false, "Eighths": true, "Ninths": true, "Twelfths": true, "Sixteenths": true, "Tiling": true}
	require.Equalf(t, want, hidden, "hidden submenus = %v; want %v", hidden, want)
	for _, n := range buildWindowActionMenu(true, false) {
		require.Falsef(t, n.kind == windowMenuNodeSubmenu && n.hidden, "submenu %q hidden with additional sizes shown", n.title)
	}
}

func TestWindowMenuListsEveryMappedRowWithoutSkips(t *testing.T) {
	items, skipped := windowMenuItems()
	require.Emptyf(t, skipped, "listed rows without a project action: %v", skipped)
	require.Lenf(t, items, 88, "listed %d items; want 88 (143 rows less 32 without a display name and 23 excluded)", len(items))
	seen := map[int]bool{}
	for _, item := range items {
		require.Falsef(t, seen[item.tag], "duplicate tag %d for %s", item.tag, item.action)
		seen[item.tag] = true
		require.Falsef(t, item.tag < menuTagWindowActionBase || item.tag >= menuTagSubmenuBase, "tag %d for %s is outside the window-action range", item.tag, item.action)
	}
	{
		name, ok := windowMenuActionForTag(menuTagNextDisplay)
		require.Falsef(t, !ok || name != "next-display", "next-display tag maps to %q, %v", name, ok)
	}
	{
		name, ok := windowMenuActionForTag(menuTagPreviousDisplay)
		require.Falsef(t, !ok || name != "previous-display", "previous-display tag maps to %q, %v", name, ok)
	}
}

func TestFlattenWindowActionMenuBalancedAndUnique(t *testing.T) {
	keys := windowActionKeyEquivalents(defaultShortcuts())
	for _, combo := range [][2]bool{{false, false}, {false, true}, {true, false}, {true, true}} {
		entries := flattenWindowActionMenu(buildWindowActionMenu(combo[0], combo[1]), keys)
		depth := 0
		tags := map[int]bool{}
		submenus := 0
		for _, e := range entries {
			switch e.Kind {
			case menuEntrySubmenuBegin:
				depth++
				submenus++
				require.Equalf(t, 1, depth, "submenus nest at depth %d; the menu has one level", depth)
				require.Falsef(t, tags[e.Tag], "duplicate submenu tag %d", e.Tag)
				tags[e.Tag] = true
			case menuEntrySubmenuEnd:
				depth--
				require.GreaterOrEqual(t, depth, 0, "submenuEnd without submenuBegin")
			case menuEntryItem:
				require.False(t, depth == 0 && e.Title == "", "item without a title")
				require.Falsef(t, tags[e.Tag], "duplicate item tag %d", e.Tag)
				tags[e.Tag] = true
			}
		}
		require.Equalf(t, 0, depth, "submenus unbalanced: depth %d at the end", depth)
		// Grouped: Move to Edge, Fourths, Sixths and the five additional submenus.
		// Additional sizes add Size and Thirds. Show all has none.
		wantSubmenus := 0
		switch {
		case combo[1]:
		case combo[0]:
			wantSubmenus = 10
		default:
			wantSubmenus = 8
		}
		if submenus != wantSubmenus {
			require.FailNowf(t, "test failure", "showAll=%v showAdditional=%v: %d submenus, want %d", combo[1], combo[0], submenus, wantSubmenus)
		}
	}
}

func TestFlattenWindowActionMenuKeyEquivalentsAndHidden(t *testing.T) {
	keys := windowActionKeyEquivalents([]Shortcut{{Key: "Left", Modifiers: []string{"Command", "Option"}, Action: "left-half"}})
	entries := flattenWindowActionMenu(buildWindowActionMenu(false, false), keys)
	for _, e := range entries {
		if e.Kind != menuEntryItem || e.Tag != menuTagWindowActionBase {
			continue
		}
		require.Falsef(t, e.Title != "Left" || e.KeyEquivalent != "\uF702" || e.ModifierMask != nsEventModifierCommand|nsEventModifierOption, "left-half entry = %+v", e)
		return
	}
	require.FailNow(t, "left-half entry not found")
}

// TestWindowMenuTablesMatchUpstream cross-checks the tables against the pinned
// Swift sources: the active order, the display names, the categories, the
// first-in-group and excluded sets, and the category titles and menu order.
func TestWindowMenuTablesMatchUpstream(t *testing.T) {
	wa, err := os.ReadFile(rectangleUpstreamWindowActionPath)
	if err != nil {
		t.Skipf("upstream checkout not present: %v", err)
	}
	cat, err := os.ReadFile(filepath.Join(filepath.Dir(rectangleUpstreamWindowActionPath), "WindowActionCategory.swift"))
	if err != nil {
		t.Skipf("upstream checkout not present: %v", err)
	}
	src := string(wa)
	section := func(start, end string) string {
		i := strings.Index(src, start)
		require.GreaterOrEqualf(t, i, 0, "%q not found", start)
		j := strings.Index(src[i+len(start):], end)
		require.GreaterOrEqualf(t, j, 0, "%q not terminated", end)
		return src[i+len(start) : i+len(start)+j]
	}
	activeBody := section("static let active = [", "]\n")
	active := regexp.MustCompile(`\b([a-z]\w*)\b`).FindAllStringSubmatch(activeBody, -1)
	var order []string
	for _, m := range active {
		order = append(order, m[1])
	}
	var wantOrder []string
	for _, row := range windowMenuActionRows {
		wantOrder = append(wantOrder, row.upstream)
	}
	require.Equalf(t, wantOrder, order, "active order differs from upstream: %d rows against %d upstream cases", len(wantOrder), len(order))

	display := map[string]string{}
	for _, m := range regexp.MustCompile(`case \.(\w+):\s*String\(localized:\s*"([^"]*)"\)`).FindAllStringSubmatch(section("var displayName: String? {", "var settingsDisplayName"), -1) {
		display[m[1]] = m[2]
	}
	category := map[string]string{}
	for _, m := range regexp.MustCompile(`case ((?:\s*\.\w+\s*,?)+)\s*:\s*return \.(\w+)`).FindAllStringSubmatch(section("var category: WindowActionCategory? {", "var classification"), -1) {
		for _, name := range regexp.MustCompile(`\.(\w+)`).FindAllStringSubmatch(m[1], -1) {
			category[name[1]] = m[2]
		}
	}
	firstInGroup := map[string]bool{}
	for _, m := range regexp.MustCompile(`case ((?:\s*\.\w+\s*,?)+)\s*:\s*return true`).FindAllStringSubmatch(section("var firstInGroup: Bool {", "var excludedFromMenu"), -1) {
		for _, name := range regexp.MustCompile(`\.(\w+)`).FindAllStringSubmatch(m[1], -1) {
			firstInGroup[name[1]] = true
		}
	}
	excluded := map[string]bool{}
	for _, m := range regexp.MustCompile(`case ((?:\s*\.\w+\s*,?)+)\s*:\s*return true`).FindAllStringSubmatch(section("var excludedFromMenu: Bool {", "var name: String"), -1) {
		for _, name := range regexp.MustCompile(`\.(\w+)`).FindAllStringSubmatch(m[1], -1) {
			excluded[name[1]] = true
		}
	}
	for _, row := range windowMenuActionRows {
		if display[row.upstream] != row.display {
			assert.Failf(t, "test failure", "%s: display %q; upstream %q", row.upstream, row.display, display[row.upstream])
		}
		if category[row.upstream] != row.category {
			assert.Failf(t, "test failure", "%s: category %q; upstream %q", row.upstream, row.category, category[row.upstream])
		}
		if firstInGroup[row.upstream] != row.firstInGroup {
			assert.Failf(t, "test failure", "%s: firstInGroup %v; upstream %v", row.upstream, row.firstInGroup, firstInGroup[row.upstream])
		}
		if excluded[row.upstream] != row.excludedFromMenu {
			assert.Failf(t, "test failure", "%s: excludedFromMenu %v; upstream %v", row.upstream, row.excludedFromMenu, excluded[row.upstream])
		}
	}
	require.Falsef(t, len(display) != 111 || len(firstInGroup) != 14 || len(excluded) != 23, "parsed %d display names, %d first-in-group and %d excluded cases", len(display), len(firstInGroup), len(excluded))

	// Category titles and menu order, from WindowActionCategory.swift.
	catSrc := string(cat)
	names := map[string]string{}
	for _, m := range regexp.MustCompile(`case \.(\w+):\s*\n\s*return NSLocalizedString\("([^"]*)"`).FindAllStringSubmatch(catSrc, -1) {
		names[m[1]] = m[2]
	}
	orderBody := catSrc[strings.Index(catSrc, "var menuOrder: Int {"):]
	orderBody = orderBody[:strings.Index(orderBody, "var displayName")]
	menuOrder := map[string]int{}
	for _, m := range regexp.MustCompile(`case \.(\w+):\s*return (\d+)`).FindAllStringSubmatch(orderBody, -1) {
		var n int
		fmt.Sscanf(m[2], "%d", &n)
		menuOrder[m[1]] = n
	}
	for name, row := range windowMenuCategoryRows {
		if names[name] != row.displayName || menuOrder[name] != row.menuOrder {
			assert.Failf(t, "test failure", "category %s: %q/%d; upstream %q/%d", name, row.displayName, row.menuOrder, names[name], menuOrder[name])
		}
	}
	for name := range windowMenuAdditionalCategories {
		{
			_, ok := windowMenuCategoryRows[name]
			assert.Truef(t, ok, "additional category %s has no title row", name)
		}
	}
	var used []string
	for _, c := range category {
		if !slices.Contains(used, c) {
			used = append(used, c)
		}
	}
	slices.Sort(used)
	var have []string
	for name := range windowMenuCategoryRows {
		have = append(have, name)
	}
	slices.Sort(have)
	require.Equalf(t, used, have, "category rows %v; upstream categories used by the active list %v", have, used)
}

func TestWindowActionKeyEquivalents(t *testing.T) {
	keys := windowActionKeyEquivalents([]Shortcut{
		{Key: "Left", Modifiers: []string{"Command", "Option"}, Action: "left-half"},
		{Key: "Left", Modifiers: []string{"Control"}, Action: "left-half"},
		{Key: "A", Modifiers: []string{"Control", "Shift"}, Action: "maximize"},
		{Key: "Return", Modifiers: []string{"Control", "Option"}, Actions: []string{"maximize", "center"}},
		{Key: "Return", Modifiers: []string{"Control", "Option"}, Action: "center"},
		{Key: "F5", Modifiers: []string{"Control"}, Action: "top-half"},
		{Key: "Minus", Modifiers: []string{"Control", "Option", "Command", "Shift"}, Action: "smaller"},
		{Key: "Delete", Modifiers: []string{"Control", "Option"}, Action: "restore"},
		{Key: "Right", Modifiers: []string{"Control"}, Action: "bottom-half"},
	})
	want := map[string]menuKeyEquivalent{
		"left-half":   {"\uF702", nsEventModifierCommand | nsEventModifierOption},
		"maximize":    {"a", nsEventModifierControl | nsEventModifierShift},
		"center":      {"\r", nsEventModifierControl | nsEventModifierOption},
		"smaller":     {"-", nsEventModifierControl | nsEventModifierOption | nsEventModifierCommand | nsEventModifierShift},
		"restore":     {"\b", nsEventModifierControl | nsEventModifierOption},
		"bottom-half": {"\uF703", nsEventModifierControl},
	}
	require.Lenf(t, keys, len(want), "keys = %v", keys)
	for action, w := range want {
		if keys[action] != w {
			assert.Failf(t, "test failure", "%s: %+v; want %+v", action, keys[action], w)
		}
	}
	{
		_, ok := keys["top-half"]
		require.False(t, ok, "a function key has no key equivalent")
	}
	{
		_, ok := menuModifierMask([]string{"Hyper"})
		require.False(t, ok, "an unknown modifier has no mask")
	}
}

func TestMenuSettingsDecodeEncodeAndImport(t *testing.T) {
	def := DefaultSettings()
	require.False(t, def.ShowAllActionsInMenu || def.ShowAdditionalSizesInMenu, "menu settings default to on; upstream reads only an explicit true")
	s, err := DecodeSettings(strings.NewReader(`{"version":1,"showAllActionsInMenu":true,"showAdditionalSizesInMenu":true}`))
	require.NoError(t, err)
	require.Falsef(t, !s.ShowAllActionsInMenu || !s.ShowAdditionalSizesInMenu, "decoded %+v", s)
	{
		_, err := DecodeSettings(strings.NewReader(`{"version":1,"showAllActionsInMenu":"yes"}`))
		require.Error(t, err, "a non-boolean showAllActionsInMenu was accepted")
	}
	data, err := EncodeSettings(s)
	require.NoError(t, err)
	back, err := DecodeSettings(strings.NewReader(string(data)))
	require.NoError(t, err)
	require.Falsef(t, !back.ShowAllActionsInMenu || !back.ShowAdditionalSizesInMenu, "round trip lost the menu settings: %s", data)
	imported, _, err := ImportRectangleConfig(strings.NewReader(`{"defaults":{"showAllActionsInMenu":{"int":1},"showAdditionalSizesInMenu":{"int":2}}}`))
	require.NoError(t, err)
	require.Falsef(t, !imported.ShowAllActionsInMenu || imported.ShowAdditionalSizesInMenu, "imported %+v", imported)
}
