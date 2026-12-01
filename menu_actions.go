package main

import (
	"sort"
	"sync"

	"github.com/amammay/gowindowmanager/internal/localize"
)

// Window-action menu (upstream issue #17, AppDelegate.addWindowActionMenuItems).
// The status menu lists the window actions that upstream lists, in upstream's
// order, grouped into submenus as upstream groups them. The tables below are the
// menu fields of WindowAction.active at commit adbc8a0, and each row maps to a
// project action through rectangleActionFor. Item images are in menu_images.go. The Mission
// Control and drag-snapping interplay is not ported. The titles are localized with
// localize (localize.go).
//
// The tree is pure: buildWindowActionMenu returns it for the two menu settings, and
// flattenWindowActionMenu turns it into the entry list that the native menu takes.
// Every action item gets the tag menuTagWindowActionBase plus the upstream raw
// value, so the native side can name next-display and previous-display without a
// lookup table of its own.

// menuTagWindowActionBase is the first tag of a window-action item. Tags 1 to 11
// belong to the fixed Ignore, Todo and Quit items of menu_bar.go.
const menuTagWindowActionBase = 1000

// menuTagSubmenuBase is the first tag of a submenu. Separators carry tag 0.
const menuTagSubmenuBase = 2000

// Tags of the two display-move items that the native menu hides on one display or
// in combined display mode. They are the raw values of nextDisplay and
// previousDisplay in rectangleWindowActionCases.
const (
	menuTagPreviousDisplay = menuTagWindowActionBase + 4
	menuTagNextDisplay     = menuTagWindowActionBase + 5
)

// windowMenuRow is one case of upstream WindowAction.active with its menu fields.
// An empty display means upstream's displayName is nil, so the menu never lists it.
type windowMenuRow struct {
	upstream         string
	display          string
	category         string
	firstInGroup     bool
	excludedFromMenu bool
}

// windowMenuCategory is an upstream WindowActionCategory that names a submenu.
type windowMenuCategory struct {
	displayName string
	menuOrder   int
}

// windowMenuAdditionalCategories are the categories hidden unless additional
// sizes are shown (upstream additionalSizeCategories, minus the ones that have no
// submenu here). windowMenuSubmenuOnlyWhenAdditional are flat items unless
// additional sizes are shown (upstream submenuOnlyWhenAdditional).
var windowMenuAdditionalCategories = map[string]bool{
	"eighths": true, "ninths": true, "twelfths": true, "sixteenths": true, "tiling": true,
}

var windowMenuSubmenuOnlyWhenAdditional = map[string]bool{"thirds": true, "size": true}

// windowMenuActionRows is WindowAction.active at commit adbc8a0, in upstream order,
// with the menu fields of each case. TestWindowMenuTablesMatchUpstream checks it
// against the pinned WindowAction.swift when that checkout is present.
var windowMenuActionRows = []windowMenuRow{
	{upstream: "leftHalf", display: "Left", category: "", firstInGroup: true, excludedFromMenu: false},
	{upstream: "rightHalf", display: "Right", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "centerHalf", display: "Center", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topHalf", display: "Top", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomHalf", display: "Bottom", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topLeft", display: "Top Left", category: "", firstInGroup: true, excludedFromMenu: false},
	{upstream: "topRight", display: "Top Right", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomLeft", display: "Bottom Left", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomRight", display: "Bottom Right", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "firstThird", display: "First Third", category: "thirds", firstInGroup: true, excludedFromMenu: false},
	{upstream: "centerThird", display: "Center Third", category: "thirds", firstInGroup: false, excludedFromMenu: false},
	{upstream: "lastThird", display: "Last Third", category: "thirds", firstInGroup: false, excludedFromMenu: false},
	{upstream: "firstTwoThirds", display: "First Two Thirds", category: "thirds", firstInGroup: false, excludedFromMenu: false},
	{upstream: "centerTwoThirds", display: "Center Two Thirds", category: "thirds", firstInGroup: false, excludedFromMenu: false},
	{upstream: "lastTwoThirds", display: "Last Two Thirds", category: "thirds", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topVerticalThird", display: "Top Third", category: "", firstInGroup: false, excludedFromMenu: true},
	{upstream: "middleVerticalThird", display: "Middle Third", category: "", firstInGroup: false, excludedFromMenu: true},
	{upstream: "bottomVerticalThird", display: "Bottom Third", category: "", firstInGroup: false, excludedFromMenu: true},
	{upstream: "topVerticalTwoThirds", display: "Top Two Thirds", category: "", firstInGroup: false, excludedFromMenu: true},
	{upstream: "bottomVerticalTwoThirds", display: "Bottom Two Thirds", category: "", firstInGroup: false, excludedFromMenu: true},
	{upstream: "maximize", display: "Maximize", category: "", firstInGroup: true, excludedFromMenu: false},
	{upstream: "almostMaximize", display: "Almost Maximize", category: "size", firstInGroup: true, excludedFromMenu: false},
	{upstream: "maximizeHeight", display: "Maximize Height", category: "size", firstInGroup: false, excludedFromMenu: false},
	{upstream: "larger", display: "Make Larger", category: "size", firstInGroup: false, excludedFromMenu: false},
	{upstream: "smaller", display: "Make Smaller", category: "size", firstInGroup: false, excludedFromMenu: false},
	{upstream: "largerWidth", display: "Larger Width", category: "size", firstInGroup: false, excludedFromMenu: true},
	{upstream: "smallerWidth", display: "Smaller Width", category: "size", firstInGroup: false, excludedFromMenu: true},
	{upstream: "largerHeight", display: "", category: "size", firstInGroup: false, excludedFromMenu: false},
	{upstream: "smallerHeight", display: "", category: "size", firstInGroup: false, excludedFromMenu: false},
	{upstream: "center", display: "Move to Center", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "centerProminently", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "restore", display: "Restore", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "nextDisplay", display: "Next Display", category: "", firstInGroup: true, excludedFromMenu: false},
	{upstream: "previousDisplay", display: "Previous Display", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "moveLeft", display: "Move Left", category: "move", firstInGroup: true, excludedFromMenu: false},
	{upstream: "moveRight", display: "Move Right", category: "move", firstInGroup: false, excludedFromMenu: false},
	{upstream: "moveUp", display: "Move Up", category: "move", firstInGroup: false, excludedFromMenu: false},
	{upstream: "moveDown", display: "Move Down", category: "move", firstInGroup: false, excludedFromMenu: false},
	{upstream: "firstFourth", display: "First Fourth", category: "fourths", firstInGroup: true, excludedFromMenu: false},
	{upstream: "secondFourth", display: "Second Fourth", category: "fourths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "thirdFourth", display: "Third Fourth", category: "fourths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "lastFourth", display: "Last Fourth", category: "fourths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "firstThreeFourths", display: "First Three Fourths", category: "fourths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "centerThreeFourths", display: "Center Three Fourths", category: "fourths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "lastThreeFourths", display: "Last Three Fourths", category: "fourths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topLeftSixth", display: "Top Left Sixth", category: "sixths", firstInGroup: true, excludedFromMenu: false},
	{upstream: "topCenterSixth", display: "Top Center Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topRightSixth", display: "Top Right Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomLeftSixth", display: "Bottom Left Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomCenterSixth", display: "Bottom Center Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomRightSixth", display: "Bottom Right Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "specified", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "reverseAll", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topLeftThird", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topRightThird", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomLeftThird", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomRightThird", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topLeftEighth", display: "Top Left 8th", category: "eighths", firstInGroup: true, excludedFromMenu: false},
	{upstream: "topCenterLeftEighth", display: "Top Center Left 8th", category: "eighths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topCenterRightEighth", display: "Top Center Right 8th", category: "eighths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topRightEighth", display: "Top Right 8th", category: "eighths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomLeftEighth", display: "Bottom Left 8th", category: "eighths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomCenterLeftEighth", display: "Bottom Center Left 8th", category: "eighths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomCenterRightEighth", display: "Bottom Center Right 8th", category: "eighths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomRightEighth", display: "Bottom Right 8th", category: "eighths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "firstVerticalEighth", display: "First Vertical Eighth", category: "eighths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "secondVerticalEighth", display: "Second Vertical Eighth", category: "eighths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "thirdVerticalEighth", display: "Third Vertical Eighth", category: "eighths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "fourthVerticalEighth", display: "Fourth Vertical Eighth", category: "eighths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "fifthVerticalEighth", display: "Fifth Vertical Eighth", category: "eighths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "sixthVerticalEighth", display: "Sixth Vertical Eighth", category: "eighths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "seventhVerticalEighth", display: "Seventh Vertical Eighth", category: "eighths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "lastVerticalEighth", display: "Last Vertical Eighth", category: "eighths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "firstVerticalSixth", display: "First Vertical Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "secondVerticalSixth", display: "Second Vertical Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "thirdVerticalSixth", display: "Third Vertical Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "fourthVerticalSixth", display: "Fourth Vertical Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "fifthVerticalSixth", display: "Fifth Vertical Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "lastVerticalSixth", display: "Last Vertical Sixth", category: "sixths", firstInGroup: false, excludedFromMenu: true},
	{upstream: "topLeftNinth", display: "Top Left Ninth", category: "ninths", firstInGroup: true, excludedFromMenu: false},
	{upstream: "topCenterNinth", display: "Top Center Ninth", category: "ninths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topRightNinth", display: "Top Right Ninth", category: "ninths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "middleLeftNinth", display: "Middle Left Ninth", category: "ninths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "middleCenterNinth", display: "Middle Center Ninth", category: "ninths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "middleRightNinth", display: "Middle Right Ninth", category: "ninths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomLeftNinth", display: "Bottom Left Ninth", category: "ninths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomCenterNinth", display: "Bottom Center Ninth", category: "ninths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomRightNinth", display: "Bottom Right Ninth", category: "ninths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topLeftTwelfth", display: "Top Left Twelfth", category: "twelfths", firstInGroup: true, excludedFromMenu: false},
	{upstream: "topCenterLeftTwelfth", display: "Top Center Left Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topCenterRightTwelfth", display: "Top Center Right Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topRightTwelfth", display: "Top Right Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "middleLeftTwelfth", display: "Middle Left Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "middleCenterLeftTwelfth", display: "Middle Center Left Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "middleCenterRightTwelfth", display: "Middle Center Right Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "middleRightTwelfth", display: "Middle Right Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomLeftTwelfth", display: "Bottom Left Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomCenterLeftTwelfth", display: "Bottom Center Left Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomCenterRightTwelfth", display: "Bottom Center Right Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomRightTwelfth", display: "Bottom Right Twelfth", category: "twelfths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topLeftSixteenth", display: "Top Left Sixteenth", category: "sixteenths", firstInGroup: true, excludedFromMenu: false},
	{upstream: "topCenterLeftSixteenth", display: "Top Center Left Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topCenterRightSixteenth", display: "Top Center Right Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "topRightSixteenth", display: "Top Right Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "upperMiddleLeftSixteenth", display: "Upper Middle Left Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "upperMiddleCenterLeftSixteenth", display: "Upper Middle Center Left Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "upperMiddleCenterRightSixteenth", display: "Upper Middle Center Right Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "upperMiddleRightSixteenth", display: "Upper Middle Right Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "lowerMiddleLeftSixteenth", display: "Lower Middle Left Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "lowerMiddleCenterLeftSixteenth", display: "Lower Middle Center Left Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "lowerMiddleCenterRightSixteenth", display: "Lower Middle Center Right Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "lowerMiddleRightSixteenth", display: "Lower Middle Right Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomLeftSixteenth", display: "Bottom Left Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomCenterLeftSixteenth", display: "Bottom Center Left Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomCenterRightSixteenth", display: "Bottom Center Right Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "bottomRightSixteenth", display: "Bottom Right Sixteenth", category: "sixteenths", firstInGroup: false, excludedFromMenu: false},
	{upstream: "doubleHeightUp", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "doubleHeightDown", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "doubleWidthLeft", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "doubleWidthRight", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "halveHeightUp", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "halveHeightDown", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "halveWidthLeft", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "halveWidthRight", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "tileAll", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "tileRows", display: "Tile in Rows", category: "tiling", firstInGroup: true, excludedFromMenu: false},
	{upstream: "tileColumns", display: "Tile in Columns", category: "tiling", firstInGroup: false, excludedFromMenu: false},
	{upstream: "cascadeAll", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "leftTodo", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "rightTodo", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "cascadeActiveApp", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "tileActiveApp", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displayOne", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displayTwo", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displayThree", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displayFour", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displayFive", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displaySix", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displaySeven", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displayEight", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "displayNine", display: "", category: "", firstInGroup: false, excludedFromMenu: false},
	{upstream: "cycleStackedWindows", display: "Cycle Stacked Windows", category: "", firstInGroup: false, excludedFromMenu: true},
	{upstream: "cycleStackedWindowsBackward", display: "Cycle Stacked Windows Backward", category: "", firstInGroup: false, excludedFromMenu: true},
}

// windowMenuCategoryRows are the upstream WindowActionCategory values that a menu
// action can name as its submenu, with displayName and menuOrder.
var windowMenuCategoryRows = map[string]windowMenuCategory{
	"eighths":    {displayName: "Eighths", menuOrder: 5},
	"fourths":    {displayName: "Fourths", menuOrder: 3},
	"move":       {displayName: "Move to Edge", menuOrder: 1},
	"ninths":     {displayName: "Ninths", menuOrder: 6},
	"sixteenths": {displayName: "Sixteenths", menuOrder: 8},
	"sixths":     {displayName: "Sixths", menuOrder: 4},
	"size":       {displayName: "Size", menuOrder: 0},
	"thirds":     {displayName: "Thirds", menuOrder: 2},
	"tiling":     {displayName: "Tiling", menuOrder: 9},
	"twelfths":   {displayName: "Twelfths", menuOrder: 7},
}

// windowMenuItem is a row that the menu lists, with its project action name.
type windowMenuItem struct {
	row    windowMenuRow
	action string
	tag    int
}

// windowMenuItems resolves the rows that the menu lists, in upstream order. A row
// is listed when it has a display name and is not excluded from the menu. The
// skipped slice names the listed rows that have no project action; the menu omits
// them, and a test prints them.
var windowMenuItemsOnce = sync.OnceValues(computeWindowMenuItems)

func windowMenuItems() ([]windowMenuItem, []string) { return windowMenuItemsOnce() }

func computeWindowMenuItems() (items []windowMenuItem, skipped []string) {
	for _, row := range windowMenuActionRows {
		if row.display == "" || row.excludedFromMenu {
			continue
		}
		name, _, _, ok := rectangleActionFor(row.upstream)
		if !ok {
			skipped = append(skipped, row.upstream)
			continue
		}
		tag := menuTagWindowActionBase + rectangleWindowActionRaw[row.upstream]
		items = append(items, windowMenuItem{row: row, action: name, tag: tag})
	}
	return items, skipped
}

// windowMenuNodeKind is the kind of one node of the window-action menu tree.
type windowMenuNodeKind int

const (
	windowMenuNodeItem windowMenuNodeKind = iota
	windowMenuNodeSeparator
	windowMenuNodeSubmenu
)

// windowMenuNode is one entry of the window-action menu: an action item, a
// separator, or a submenu that holds items. Hidden marks a submenu that upstream
// hides unless additional sizes are shown.
type windowMenuNode struct {
	kind   windowMenuNodeKind
	action string
	tag    int
	title  string
	image  string
	hidden bool
	items  []windowMenuNode
}

// buildWindowActionMenu returns the window-action menu for the two menu settings,
// following upstream addWindowActionMenuItems. With showAllActions every item is
// flat. Otherwise the thirds and size items are flat unless showAdditional is set,
// the categories of fourths, sixths and move are always submenus, and the
// additional categories are submenus that are hidden unless showAdditional is set.
// Separators fall before each first-in-group item, except that almost-maximize has
// none while the size items are flat. The category submenus follow a separator
// and are sorted by upstream menuOrder, and the menu ends with a separator.
func buildWindowActionMenu(showAdditional, showAllActions bool) []windowMenuNode {
	items, _ := windowMenuItems()
	var top []windowMenuNode
	type categoryMenu struct {
		category string
		items    []windowMenuNode
	}
	var categories []*categoryMenu
	for _, item := range items {
		row := item.row
		node := windowMenuNode{kind: windowMenuNodeItem, action: item.action, tag: item.tag, title: localize.Text(row.display), image: windowMenuImageNames[row.upstream]}
		if !showAllActions && row.category != "" {
			if !(windowMenuSubmenuOnlyWhenAdditional[row.category] && !showAdditional) {
				if len(top) != 0 && row.firstInGroup {
					categories = append(categories, &categoryMenu{category: row.category})
				}
				if n := len(categories); n > 0 {
					categories[n-1].items = append(categories[n-1].items, node)
				}
				continue
			}
		}
		showSeparator := row.firstInGroup && !(row.upstream == "almostMaximize" && !showAdditional)
		if len(top) != 0 && showSeparator {
			top = append(top, windowMenuNode{kind: windowMenuNodeSeparator})
		}
		top = append(top, node)
	}
	if len(categories) > 0 {
		top = append(top, windowMenuNode{kind: windowMenuNodeSeparator})
		sort.SliceStable(categories, func(i, j int) bool {
			return windowMenuCategoryRows[categories[i].category].menuOrder < windowMenuCategoryRows[categories[j].category].menuOrder
		})
		for _, c := range categories {
			top = append(top, windowMenuNode{
				kind:   windowMenuNodeSubmenu,
				title:  localize.Text(windowMenuCategoryRows[c.category].displayName),
				hidden: windowMenuAdditionalCategories[c.category] && !showAdditional,
				items:  c.items,
			})
		}
	}
	return append(top, windowMenuNode{kind: windowMenuNodeSeparator})
}

// menuEntryKind is the kind of one entry of the flat menu list that the native menu
// takes. The values match RG_MENU_* in native_darwin.h.
type menuEntryKind int

const (
	menuEntryItem menuEntryKind = iota
	menuEntrySeparator
	menuEntrySubmenuBegin
	menuEntrySubmenuEnd
)

// menuEntry is one entry of the flat menu list. A submenuBegin entry opens a
// submenu that the next submenuEnd entry closes; items between them belong to it.
// KeyEquivalent and ModifierMask are the NSMenuItem key equivalent of an item, which
// the native menu shows only while the shortcuts are not paused. Disabled shows the
// item greyed out and not clickable.
type menuEntry struct {
	Kind          menuEntryKind
	Tag           int
	Title         string
	Image         string
	Hidden        bool
	Disabled      bool
	KeyEquivalent string
	ModifierMask  uint64
}

// flattenWindowActionMenu turns a tree into the flat entry list. keys maps an action
// name to its key equivalent; an action without one gets none. Submenu tags are
// assigned in order from menuTagSubmenuBase.
func flattenWindowActionMenu(nodes []windowMenuNode, keys map[string]menuKeyEquivalent) []menuEntry {
	var out []menuEntry
	submenus := 0
	var walk func([]windowMenuNode)
	walk = func(list []windowMenuNode) {
		for _, n := range list {
			switch n.kind {
			case windowMenuNodeItem:
				e := menuEntry{Kind: menuEntryItem, Tag: n.tag, Title: n.title, Image: n.image}
				if k, ok := keys[n.action]; ok {
					e.KeyEquivalent, e.ModifierMask = k.key, k.mask
				}
				out = append(out, e)
			case windowMenuNodeSeparator:
				out = append(out, menuEntry{Kind: menuEntrySeparator})
			case windowMenuNodeSubmenu:
				submenus++
				out = append(out, menuEntry{Kind: menuEntrySubmenuBegin, Tag: menuTagSubmenuBase + submenus, Title: n.title, Hidden: n.hidden})
				walk(n.items)
				out = append(out, menuEntry{Kind: menuEntrySubmenuEnd})
			}
		}
	}
	walk(nodes)
	return out
}

// windowMenuActionForTag returns the project action of a window-action item tag.
func windowMenuActionForTag(tag int) (string, bool) {
	items, _ := windowMenuItems()
	for _, item := range items {
		if item.tag == tag {
			return item.action, true
		}
	}
	return "", false
}

// menuKeyEquivalent is the key equivalent that an action item shows.
type menuKeyEquivalent struct {
	key  string
	mask uint64
}

// NSEvent modifier flags, as NSEventModifierFlags.
const (
	nsEventModifierShift   uint64 = 1 << 17
	nsEventModifierControl uint64 = 1 << 18
	nsEventModifierOption  uint64 = 1 << 19
	nsEventModifierCommand uint64 = 1 << 20
)

// menuKeyNames maps the shortcut key names that a menu can show to their NSMenuItem
// key equivalents. Letters and digits are lowercase, as upstream lowercases them.
// Arrow keys use the NSEvent function-key characters, and Return, Tab, Space,
// Delete and Escape use their control characters. Function and keypad keys have no
// entry, so an action bound to one shows no key equivalent.
var menuKeyNames = func() map[string]string {
	m := map[string]string{
		"Left": "", "Right": "", "Up": "", "Down": "",
		"Return": "\r", "Tab": "\t", "Space": " ", "Delete": "\b", "Escape": "\x1b",
		"Equal": "=", "Minus": "-", "RightBracket": "]", "LeftBracket": "[",
		"Quote": "'", "Semicolon": ";", "Backslash": "\\", "Comma": ",",
		"Slash": "/", "Period": ".", "Grave": "`",
	}
	for c := 'A'; c <= 'Z'; c++ {
		m[string(c)] = string(c + ('a' - 'A'))
	}
	for c := '0'; c <= '9'; c++ {
		m[string(c)] = string(c)
	}
	return m
}()

// menuModifierMask converts shortcut modifier names to NSEvent modifier flags. It
// reports false for a name that has no flag.
func menuModifierMask(modifiers []string) (uint64, bool) {
	var mask uint64
	for _, m := range modifiers {
		switch m {
		case "Shift":
			mask |= nsEventModifierShift
		case "Control":
			mask |= nsEventModifierControl
		case "Option":
			mask |= nsEventModifierOption
		case "Command":
			mask |= nsEventModifierCommand
		default:
			return 0, false
		}
	}
	return mask, true
}

// windowActionKeyEquivalents returns, for each action, the key equivalent of its
// first configured single-action shortcut. A group shortcut is skipped, and an
// action whose first shortcut has no key equivalent gets none.
func windowActionKeyEquivalents(shortcuts []Shortcut) map[string]menuKeyEquivalent {
	keys := map[string]menuKeyEquivalent{}
	seen := map[string]bool{}
	for _, s := range shortcuts {
		actions := shortcutActionList(s)
		if len(actions) != 1 || seen[actions[0]] {
			continue
		}
		seen[actions[0]] = true
		key, ok := menuKeyNames[s.Key]
		if !ok {
			continue
		}
		mask, ok := menuModifierMask(s.Modifiers)
		if !ok {
			continue
		}
		keys[actions[0]] = menuKeyEquivalent{key: key, mask: mask}
	}
	return keys
}
