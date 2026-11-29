package main

import (
	"fmt"
	"sort"
	"strings"
)

// The action catalogue: every action name, its aliases and description, and the
// parameters placeOnSplit reads to compute its rectangle.

type actionKind uint8

const (
	kindMax actionKind = iota
	kindHalf
	kindCorner
	kindCenteredFraction
	kindOrientedBand
	kindVerticalBand
	kindAxisBand
	kindGrid
	kindMaxHeight
	kindAlmostMax
	kindCenter
	kindCenterProminent
	kindMove
	kindDisplayNext
	kindDisplayPrev
	kindDisplayIndex
	kindResize
	kindHalfDouble
	kindSpecified
	kindMultiWindow
	// kindStackCycle is a stacked-window cycle (cycle-stacked-windows). It raises
	// windows of another stack and is never a placement.
	kindStackCycle
	// kindTodo is a Todo reflow (left-todo, right-todo). It moves the Todo window
	// and the windows on its display, and is never a placement.
	kindTodo
)

type ActionDefinition struct {
	Name, Description                                        string
	Aliases                                                  []string
	kind                                                     actionKind
	index, count                                             int
	span                                                     float64
	cornerX, cornerY                                         int
	colsLandscape, rowsLandscape, colsPortrait, rowsPortrait int
	gridIndex                                                int
	transposePortrait                                        bool
	direction                                                string
}

var actionDefinitions = makeActionDefinitions()
var actionByName = makeActionIndex()

func makeActionDefinitions() []ActionDefinition {
	var defs []ActionDefinition
	add := func(d ActionDefinition) { d.Description = strings.ReplaceAll(d.Name, "-", " "); defs = append(defs, d) }
	for _, d := range []ActionDefinition{
		{Name: "tile-active-app", kind: kindMultiWindow},
		{Name: "cascade-active-app", kind: kindMultiWindow},
		{Name: "tile-all", kind: kindMultiWindow},
		{Name: "cascade-all", kind: kindMultiWindow},
		{Name: "reverse-all", kind: kindMultiWindow},
		{Name: "tile-rows", kind: kindMultiWindow},
		{Name: "tile-columns", kind: kindMultiWindow},
		{Name: "cycle-stacked-windows", kind: kindStackCycle, direction: "forward"},
		{Name: "cycle-stacked-windows-backward", kind: kindStackCycle, direction: "backward"},
		{Name: "left-todo", kind: kindTodo},
		{Name: "right-todo", kind: kindTodo},
		{Name: "maximize", Aliases: []string{"max"}, kind: kindMax},
		{Name: "left-half", Aliases: []string{"left"}, kind: kindHalf, direction: "left"},
		{Name: "right-half", Aliases: []string{"right"}, kind: kindHalf, direction: "right"},
		{Name: "top-half", kind: kindHalf, direction: "top"},
		{Name: "bottom-half", kind: kindHalf, direction: "bottom"},
		{Name: "top-left", kind: kindCorner, cornerX: -1, cornerY: -1},
		{Name: "top-right", kind: kindCorner, cornerX: 1, cornerY: -1},
		{Name: "bottom-left", kind: kindCorner, cornerX: -1, cornerY: 1},
		{Name: "bottom-right", kind: kindCorner, cornerX: 1, cornerY: 1},
		{Name: "center-half", kind: kindCenteredFraction, span: .5},
		{Name: "first-third", kind: kindOrientedBand, index: 0, count: 3, span: 1.0 / 3},
		{Name: "center-third", kind: kindOrientedBand, index: 1, count: 3, span: 1.0 / 3},
		{Name: "last-third", kind: kindOrientedBand, index: 2, count: 3, span: 1.0 / 3},
		{Name: "first-two-thirds", kind: kindOrientedBand, index: 0, count: 3, span: 2.0 / 3},
		{Name: "center-two-thirds", kind: kindOrientedBand, index: 1, count: 3, span: 2.0 / 3},
		{Name: "last-two-thirds", kind: kindOrientedBand, index: 2, count: 3, span: 2.0 / 3},
		{Name: "first-fourth", kind: kindOrientedBand, index: 0, count: 4, span: .25},
		{Name: "second-fourth", kind: kindOrientedBand, index: 1, count: 4, span: .25},
		{Name: "third-fourth", kind: kindOrientedBand, index: 2, count: 4, span: .25},
		{Name: "last-fourth", kind: kindOrientedBand, index: 3, count: 4, span: .25},
		{Name: "first-three-fourths", kind: kindOrientedBand, index: 0, count: 4, span: .75},
		{Name: "center-three-fourths", kind: kindOrientedBand, index: 1, count: 4, span: .75},
		{Name: "last-three-fourths", kind: kindOrientedBand, index: 3, count: 4, span: .75},
		{Name: "top-vertical-third", kind: kindVerticalBand, index: 0, count: 3, span: 1.0 / 3},
		{Name: "middle-vertical-third", kind: kindVerticalBand, index: 1, count: 3, span: 1.0 / 3},
		{Name: "bottom-vertical-third", kind: kindVerticalBand, index: 2, count: 3, span: 1.0 / 3},
		{Name: "top-vertical-two-thirds", kind: kindVerticalBand, index: 0, count: 3, span: 2.0 / 3},
		{Name: "bottom-vertical-two-thirds", kind: kindVerticalBand, index: 2, count: 3, span: 2.0 / 3},
		{Name: "top-left-third", kind: kindCorner, cornerX: -1, cornerY: -1, span: 1.0 / 3},
		{Name: "top-right-third", kind: kindCorner, cornerX: 1, cornerY: -1, span: 1.0 / 3},
		{Name: "bottom-left-third", kind: kindCorner, cornerX: -1, cornerY: 1, span: 1.0 / 3},
		{Name: "bottom-right-third", kind: kindCorner, cornerX: 1, cornerY: 1, span: 1.0 / 3},
		{Name: "maximize-height", kind: kindMaxHeight},
		{Name: "almost-maximize", kind: kindAlmostMax},
		{Name: "center", kind: kindCenter},
		{Name: "center-prominently", kind: kindCenterProminent},
		{Name: "specified", kind: kindSpecified},
		{Name: "move-left", kind: kindMove, direction: "left"},
		{Name: "move-right", kind: kindMove, direction: "right"},
		{Name: "move-up", kind: kindMove, direction: "up"},
		{Name: "move-down", kind: kindMove, direction: "down"},
		{Name: "next-display", kind: kindDisplayNext},
		{Name: "previous-display", kind: kindDisplayPrev},
	} {
		add(d)
	}
	for _, name := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height", "halve-height-up", "halve-height-down", "halve-width-left", "halve-width-right", "double-height-up", "double-height-down", "double-width-left", "double-width-right"} {
		kind := kindResize
		if strings.HasPrefix(name, "halve-") || strings.HasPrefix(name, "double-") {
			kind = kindHalfDouble
		}
		add(ActionDefinition{Name: name, kind: kind})
	}

	// Rectangle's grid catalogue is row-major on most displays. Sixth actions
	// transpose their row and column on portrait screens; eighths and twelfths
	// retain the row-major ordinal in their portrait grids.
	grid := func(names []string, cl, rl, cp, rp int, transpose bool) {
		for i, name := range names {
			add(ActionDefinition{Name: name, kind: kindGrid, colsLandscape: cl, rowsLandscape: rl, colsPortrait: cp, rowsPortrait: rp, gridIndex: i, transposePortrait: transpose})
		}
	}
	grid([]string{"top-left-sixth", "top-center-sixth", "top-right-sixth", "bottom-left-sixth", "bottom-center-sixth", "bottom-right-sixth"}, 3, 2, 2, 3, true)
	grid([]string{"top-left-eighth", "top-center-left-eighth", "top-center-right-eighth", "top-right-eighth", "bottom-left-eighth", "bottom-center-left-eighth", "bottom-center-right-eighth", "bottom-right-eighth"}, 4, 2, 2, 4, false)
	grid([]string{"top-left-ninth", "top-center-ninth", "top-right-ninth", "middle-left-ninth", "middle-center-ninth", "middle-right-ninth", "bottom-left-ninth", "bottom-center-ninth", "bottom-right-ninth"}, 3, 3, 3, 3, false)
	grid([]string{"top-left-twelfth", "top-center-left-twelfth", "top-center-right-twelfth", "top-right-twelfth", "middle-left-twelfth", "middle-center-left-twelfth", "middle-center-right-twelfth", "middle-right-twelfth", "bottom-left-twelfth", "bottom-center-left-twelfth", "bottom-center-right-twelfth", "bottom-right-twelfth"}, 4, 3, 3, 4, false)
	grid([]string{"top-left-sixteenth", "top-center-left-sixteenth", "top-center-right-sixteenth", "top-right-sixteenth", "upper-middle-left-sixteenth", "upper-middle-center-left-sixteenth", "upper-middle-center-right-sixteenth", "upper-middle-right-sixteenth", "lower-middle-left-sixteenth", "lower-middle-center-left-sixteenth", "lower-middle-center-right-sixteenth", "lower-middle-right-sixteenth", "bottom-left-sixteenth", "bottom-center-left-sixteenth", "bottom-center-right-sixteenth", "bottom-right-sixteenth"}, 4, 4, 4, 4, false)
	for _, n := range []int{6, 8} {
		for i := 0; i < n; i++ {
			name := ordinalName(i+1, n) + "-vertical-" + ordinalWord(n)
			add(ActionDefinition{Name: name, kind: kindAxisBand, index: i, count: n, span: 1.0 / float64(n)})
		}
	}
	for i := 0; i < 9; i++ {
		word := []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}[i]
		add(ActionDefinition{Name: "display-" + word, Aliases: []string{fmt.Sprintf("display-%d", i+1)}, kind: kindDisplayIndex, index: i})
	}
	sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
	return defs
}

func ordinalName(index, count int) string {
	words := []string{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "last"}
	if index == count {
		return "last"
	}
	return words[index-1]
}
func ordinalWord(n int) string {
	if n == 6 {
		return "sixth"
	}
	return "eighth"
}

func makeActionIndex() map[string]ActionDefinition {
	m := make(map[string]ActionDefinition, len(actionDefinitions)*2)
	for _, d := range actionDefinitions {
		m[d.Name] = d
		for _, a := range d.Aliases {
			m[a] = d
		}
	}
	return m
}

func LookupAction(name string) (ActionDefinition, bool) { d, ok := actionByName[name]; return d, ok }
func IsAction(name string) bool                         { _, ok := LookupAction(name); return ok }
func ActionList() []ActionDefinition                    { return append([]ActionDefinition(nil), actionDefinitions...) }
func FormatActionList() string {
	var b strings.Builder
	for _, d := range actionDefinitions {
		fmt.Fprintf(&b, "%-38s %s\n", d.Name, d.Description)
	}
	fmt.Fprintf(&b, "%-38s %s\n", "restore", "restore the focused window in the current listener session")
	return b.String()
}
