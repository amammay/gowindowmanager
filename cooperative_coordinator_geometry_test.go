package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Frames in these tests are upstream's y-up space unless a test says it flips
// them. The screen is 1000 by 800 at the origin, so its top edge is y = 800.
// Expected values are derived by hand from CooperativeResizeCoordinator.swift.
// Where a value is not obvious, the case says why.

var coopGeomScreen = Rect{0, 0, 1000, 800}

// coopGeomCfg returns a config with the default cycle selection (1/2, 2/3, 1/3,
// in cycling order), the horizontal corner axis, and subsequent resizes on.
func coopGeomCfg(split sideSplit, gap float64) coopGeometryConfig {
	return coopGeometryConfig{
		Split:             split,
		CycleFractions:    []float64{0.5, 2.0 / 3, 1.0 / 3},
		CornerAxis:        cornerCycleExpansionHorizontal,
		GapSize:           gap,
		SubsequentResizes: true,
	}
}

// coopGeomSplit is a split of 40 percent of the width on the left and 25 percent
// of the height at the top. Its left half is 400 wide, its top half 200 tall,
// and its right and bottom shares are the complements.
var coopGeomSplit = sideSplit{horizontal: 0.4, vertical: 0.25}

// coopGeomEven is the even split, under which the configured halves and corners
// are half the screen.
var coopGeomEven = sideSplit{horizontal: 0.5, vertical: 0.5}

func coopGeomCorner(t *testing.T, name string, got Rect, ok bool, want Rect) {
	t.Helper()
	require.Truef(t, ok, "%s: got no frame, want %+v", name, want)
	coopExpectRect(t, name, got, want)
}

func TestCoopFlipIsItsOwnInverse(t *testing.T) {
	// A top-left rect at y 25 with height 200 on a 900 point primary display
	// spans y 25..225 from the top, which is y 675..875 from the bottom.
	r := Rect{0, 25, 100, 200}
	flipped := coopFlip(r, 900)
	coopExpectRect(t, "flip", flipped, Rect{0, 675, 100, 200})
	coopExpectRect(t, "flip twice", coopFlip(flipped, 900), r)
}

func TestCoopAxisSideAndMovedEdgeTables(t *testing.T) {
	type row struct {
		action     string
		cornerAxis int
		axis       int
		side       coopSide
		edge       coopMovedEdge
	}
	horizontal := cornerCycleExpansionHorizontal
	vertical := cornerCycleExpansionVertical
	rows := []row{
		{"left-half", horizontal, cornerCycleExpansionHorizontal, coopSideLeft, coopEdgeRight},
		{"right-half", horizontal, cornerCycleExpansionHorizontal, coopSideRight, coopEdgeLeft},
		{"top-half", horizontal, cornerCycleExpansionVertical, coopSideTop, coopEdgeBottom},
		{"bottom-half", horizontal, cornerCycleExpansionVertical, coopSideBottom, coopEdgeTop},
		// A corner anchors to its horizontal side when the corner axis is
		// horizontal, so its moved edge is the horizontal one.
		{"top-left", horizontal, horizontal, coopSideLeft, coopEdgeRight},
		{"top-right", horizontal, horizontal, coopSideRight, coopEdgeLeft},
		{"bottom-left", horizontal, horizontal, coopSideLeft, coopEdgeRight},
		{"bottom-right", horizontal, horizontal, coopSideRight, coopEdgeLeft},
		// With a vertical corner axis the vertical side is the anchor instead.
		{"top-left", vertical, vertical, coopSideTop, coopEdgeBottom},
		{"top-right", vertical, vertical, coopSideTop, coopEdgeBottom},
		{"bottom-left", vertical, vertical, coopSideBottom, coopEdgeTop},
		{"bottom-right", vertical, vertical, coopSideBottom, coopEdgeTop},
	}
	landscape, portrait := Rect{0, 0, 1600, 900}, Rect{0, 0, 900, 1600}
	for _, r := range rows {
		cfg := coopGeometryConfig{CornerAxis: r.cornerAxis}
		axis, ok := coopAxisFor(r.action, cfg, landscape)
		assert.Falsef(t, !ok || axis != r.axis, "coopAxisFor(%s, corner %d) = %d, %v; want %d", r.action, r.cornerAxis, axis, ok, r.axis)
		{
			portraitAxis, _ := coopAxisFor(r.action, cfg, portrait)
			assert.Equalf(t, axis, portraitAxis, "coopAxisFor(%s, corner %d) on a portrait screen = %d; want %d", r.action, r.cornerAxis, portraitAxis, axis)
		}
		side, ok := coopSideFor(r.action, axis)
		assert.Falsef(t, !ok || side != r.side, "coopSideFor(%s, corner %d) = %d, %v; want %d", r.action, r.cornerAxis, side, ok, r.side)
		edge, ok := coopMovedEdgeFor(r.action, axis)
		assert.Falsef(t, !ok || edge != r.edge, "coopMovedEdgeFor(%s, corner %d) = %d, %v; want %d", r.action, r.cornerAxis, edge, ok, r.edge)
	}

	// The display orientation mode (#1962) resolves per screen: a corner
	// expands horizontally on a landscape screen and vertically on a portrait
	// or square one, and its moved edge follows that axis. Halves keep theirs.
	orientation := coopGeometryConfig{CornerAxis: cornerCycleExpansionDisplayOrientation}
	for _, tc := range []struct {
		action string
		screen Rect
		axis   int
		edge   coopMovedEdge
	}{
		{"top-left", landscape, horizontal, coopEdgeRight},
		{"bottom-right", landscape, horizontal, coopEdgeLeft},
		{"top-left", portrait, vertical, coopEdgeBottom},
		{"bottom-right", portrait, vertical, coopEdgeTop},
		{"top-right", Rect{0, 0, 1000, 1000}, vertical, coopEdgeBottom},
		{"left-half", portrait, horizontal, coopEdgeRight},
		{"top-half", landscape, vertical, coopEdgeBottom},
	} {
		axis, ok := coopAxisFor(tc.action, orientation, tc.screen)
		assert.Falsef(t, !ok || axis != tc.axis, "coopAxisFor(%s, orientation, %v) = %d, %v; want %d", tc.action, tc.screen, axis, ok, tc.axis)
		{
			edge, ok := coopMovedEdgeFor(tc.action, axis)
			assert.Falsef(t, !ok || edge != tc.edge, "coopMovedEdgeFor(%s, %d) = %d, %v; want %d", tc.action, axis, edge, ok, tc.edge)
		}
	}

	cfg := coopGeometryConfig{CornerAxis: horizontal}
	for _, action := range []string{"maximize", "center", "left-third", ""} {
		{
			_, ok := coopAxisFor(action, cfg, landscape)
			assert.Falsef(t, ok, "coopAxisFor(%q) reported an axis", action)
		}
		{
			_, ok := coopSideFor(action, horizontal)
			assert.Falsef(t, ok, "coopSideFor(%q) reported a side", action)
		}
		{
			_, ok := coopMovedEdgeFor(action, horizontal)
			assert.Falsef(t, ok, "coopMovedEdgeFor(%q) reported a moved edge", action)
		}
		assert.Falsef(t, coopIsCornerAction(action), "coopIsCornerAction(%q) = true", action)
	}
	for _, action := range []string{"top-left", "top-right", "bottom-left", "bottom-right"} {
		assert.Truef(t, coopIsCornerAction(action), "coopIsCornerAction(%q) = false", action)
	}
	assert.Falsef(t, coopIsCornerAction("left-half"), "coopIsCornerAction(left-half) = true")
}

func TestCoopAllowsResizeBySource(t *testing.T) {
	// Upstream resizes cooperatively only for a keyboard shortcut and for
	// drag-to-snap. Menu items, URL and one-shot commands, title bar actions and
	// new-window placements do not.
	want := map[coopSource]bool{
		coopSourceKeyboardShortcut: true,
		coopSourceDragToSnap:       true,
		coopSourceMenuItem:         false,
		coopSourceURL:              false,
		coopSourceTitleBar:         false,
		coopSourceNewWindow:        false,
	}
	for source, allowed := range want {
		{
			got := coopAllowsResize(source)
			assert.Equalf(t, allowed, got, "coopAllowsResize(%d) = %v, want %v", source, got, allowed)
		}
	}
}

func TestCoopConfiguredActionFramesWithoutGaps(t *testing.T) {
	cfg := coopGeomCfg(coopGeomSplit, 0)
	// Width 1000 and height 800 with the 40/60 horizontal split and the
	// 25/75 vertical split. A trailing side takes the complement of its ratio.
	cases := map[string]Rect{
		"left-half":    {0, 0, 400, 800},
		"right-half":   {400, 0, 600, 800},
		"top-half":     {0, 600, 1000, 200},
		"bottom-half":  {0, 0, 1000, 600},
		"top-left":     {0, 600, 400, 200},
		"top-right":    {400, 600, 600, 200},
		"bottom-left":  {0, 0, 400, 600},
		"bottom-right": {400, 0, 600, 600},
	}
	for action, want := range cases {
		got, ok := coopConfiguredActionFrame(cfg, action, coopGeomScreen)
		coopGeomCorner(t, "configured "+action, got, ok, want)
	}
	{
		_, ok := coopConfiguredActionFrame(cfg, "maximize", coopGeomScreen)
		assert.Falsef(t, ok, "configured maximize returned a frame")
	}
}

func TestCoopConfiguredActionFramesWithGaps(t *testing.T) {
	cfg := coopGeomCfg(coopGeomSplit, 10)
	// Each gapped frame is the configured frame inset by 10 on every side. A
	// shared edge then grows back by 5, which is half the gap, so a neighbor
	// across the shared edge sees a full 10 point gap. Shared edges come from
	// WindowAction.gapSharedEdge: left-half shares its right edge, top-left shares
	// its bottom and right edges, and so on.
	cases := map[string]Rect{
		"left-half":    {10, 10, 385, 780},
		"right-half":   {405, 10, 585, 780},
		"top-half":     {10, 605, 980, 185},
		"bottom-half":  {10, 10, 980, 585},
		"top-left":     {10, 605, 385, 185},
		"bottom-right": {405, 10, 585, 585},
	}
	for action, want := range cases {
		got, ok := coopConfiguredActionFrame(cfg, action, coopGeomScreen)
		require.Truef(t, ok, "configured %s: no frame", action)
		coopGeomCorner(t, "gapped "+action, coopGappedFrame(cfg, got, action), true, want)
	}

	// With skipGapTopEdge a top edge that is not shared runs to the screen's top
	// edge. The top half shares only its bottom edge, so its top moves up a full
	// gap to y 800.
	skip := cfg
	skip.SkipGapTopEdge = true
	topHalf, _ := coopConfiguredActionFrame(skip, "top-half", coopGeomScreen)
	gapped := coopGappedFrame(skip, topHalf, "top-half")
	coopGeomCorner(t, "skip-top top-half", gapped, true, Rect{10, 605, 980, 195})
	if gapped.stdMaxY() != coopGeomScreen.stdMaxY() {
		assert.Failf(t, "test failure", "skip-top top-half top = %v, want the screen top %v", gapped.stdMaxY(), coopGeomScreen.stdMaxY())
	}

	// A non-gap action is returned unchanged, even with a gap configured.
	plain := Rect{0, 0, 500, 800}
	coopExpectRect(t, "maximize gap", coopGappedFrame(cfg, plain, "maximize"), plain)
}

func TestCoopCycleTargetFramesPerCornerAndAxis(t *testing.T) {
	cfg := coopGeomCfg(coopGeomSplit, 0)
	type cycle struct {
		fraction float64
		want     Rect
	}
	// Top-left on the horizontal axis: the width cycles, and the height keeps the
	// 25 percent top split (200 tall, at y 600). 2/3 of 1000 is 666.67, which floors
	// to 666. 1/3 floors to 333.
	cases := []struct {
		name   string
		action string
		axis   int
		want   []cycle
	}{
		{"top-left horizontal", "top-left", cornerCycleExpansionHorizontal, []cycle{
			{0.5, Rect{0, 600, 500, 200}},
			{2.0 / 3, Rect{0, 600, 666, 200}},
			{1.0 / 3, Rect{0, 600, 333, 200}},
		}},
		// Top-left on the vertical axis: the height cycles and the width keeps the
		// 40 percent left split (400 wide). The height is anchored to the top, so
		// its origin moves as the height changes.
		{"top-left vertical", "top-left", cornerCycleExpansionVertical, []cycle{
			{0.5, Rect{0, 400, 400, 400}},
			{2.0 / 3, Rect{0, 267, 400, 533}},
			{1.0 / 3, Rect{0, 534, 400, 266}},
		}},
		{"bottom-right horizontal", "bottom-right", cornerCycleExpansionHorizontal, []cycle{
			{0.5, Rect{500, 0, 500, 600}},
			{2.0 / 3, Rect{334, 0, 666, 600}},
			{1.0 / 3, Rect{667, 0, 333, 600}},
		}},
		// The half cycles use the even fraction of the screen. Upstream does not
		// apply the configured split to the 1/2 entry here, so the left half at 1/2 is
		// 500 wide, not the 400 of the configured split.
		{"left-half", "left-half", cornerCycleExpansionHorizontal, []cycle{
			{0.5, Rect{0, 0, 500, 800}},
			{2.0 / 3, Rect{0, 0, 666, 800}},
			{1.0 / 3, Rect{0, 0, 333, 800}},
		}},
		{"right-half", "right-half", cornerCycleExpansionHorizontal, []cycle{
			{0.5, Rect{500, 0, 500, 800}},
			{2.0 / 3, Rect{334, 0, 666, 800}},
			{1.0 / 3, Rect{667, 0, 333, 800}},
		}},
		{"top-half", "top-half", cornerCycleExpansionVertical, []cycle{
			{0.5, Rect{0, 400, 1000, 400}},
			{2.0 / 3, Rect{0, 267, 1000, 533}},
			{1.0 / 3, Rect{0, 534, 1000, 266}},
		}},
		{"bottom-half", "bottom-half", cornerCycleExpansionVertical, []cycle{
			{0.5, Rect{0, 0, 1000, 400}},
			{2.0 / 3, Rect{0, 0, 1000, 533}},
			{1.0 / 3, Rect{0, 0, 1000, 266}},
		}},
	}
	for _, tc := range cases {
		c := cfg
		// The corner's expansion axis comes from the case, not the default.
		c.CornerAxis = tc.axis
		frames := coopCycleTargetFrames(c, tc.action, coopGeomScreen, tc.axis)
		require.Lenf(t, frames, len(tc.want), "%s: %d frames, want %d", tc.name, len(frames), len(tc.want))
		for i, w := range tc.want {
			if frames[i].fraction != w.fraction {
				assert.Failf(t, "test failure", "%s[%d] fraction = %v, want %v", tc.name, i, frames[i].fraction, w.fraction)
			}
			coopExpectRect(t, tc.name, frames[i].gappedFrame, w.want)
		}
	}

	{
		got := coopCycleTargetFrames(cfg, "maximize", coopGeomScreen, cornerCycleExpansionHorizontal)
		assert.Lenf(t, got, 0, "maximize has %d cycle frames, want none", len(got))
	}

	// A gap insets each cycle frame the same way as the configured one. The
	// half at 1/2 is 500 wide, shares its right edge, and so becomes 485 wide.
	gapped := coopGeomCfg(coopGeomSplit, 10)
	frames := coopCycleTargetFrames(gapped, "left-half", coopGeomScreen, cornerCycleExpansionHorizontal)
	coopExpectRect(t, "gapped 1/2 left-half", frames[0].gappedFrame, Rect{10, 10, 485, 780})
}

func TestCoopCycleFractionsSetOrder(t *testing.T) {
	// The cycle frames follow the fraction order of the config, which is the
	// cycling order. A selection of 1/3 then 1/2 cycles in that order.
	cfg := coopGeomCfg(coopGeomSplit, 0)
	cfg.CycleFractions = []float64{1.0 / 3, 0.5}
	frames := coopCycleTargetFrames(cfg, "left-half", coopGeomScreen, cornerCycleExpansionHorizontal)
	require.Falsef(t, len(frames) != 2 || frames[0].fraction != 1.0/3 || frames[1].fraction != 0.5, "cycle order = %+v, want 1/3 then 1/2", frames)
	copied := coopSortedCycleFractions(cfg)
	copied[0] = 99
	assert.Equalf(t, float64(1.0/3), cfg.CycleFractions[0], "coopSortedCycleFractions returned an alias of the config")
}

// TestCoopConfiguredFramesMatchRepoPlacement checks that the configured frames,
// flipped into this repo's top-left space, equal the placements that the repo
// already makes for the same visible frame and split. The gap is zero, because
// the repo's placements have no gaps. The split is 30 percent on the left and
// top and 60 percent on the top, to test both axes.
func TestCoopConfiguredFramesMatchRepoPlacement(t *testing.T) {
	const primaryTop = 900.0
	split := sideSplit{horizontal: 0.3, vertical: 0.6}
	cfg := coopGeomCfg(split, 0)
	// The visible frames are in the repo's top-left space. A menu bar takes the
	// top 25 points of the first, and the second is a display offset from the origin.
	visibles := []Rect{
		{0, 25, 1440, 875},
		{100, 50, 1000, 700},
	}
	actions := []string{"left-half", "right-half", "top-half", "bottom-half",
		"top-left", "top-right", "bottom-left", "bottom-right"}
	window := Rect{10, 10, 100, 100}
	for _, visible := range visibles {
		yUp := coopFlip(visible, primaryTop)
		for _, action := range actions {
			got, ok := coopConfiguredActionFrame(cfg, action, yUp)
			require.Truef(t, ok, "%s: no configured frame", action)
			var want Rect
			if coopIsCornerAction(action) {
				want = cornerSplitPlacement(window, visible, action, split)
			} else {
				want = halfSplitPlacement(window, visible, action, split)
			}
			coopExpectRect(t, "repo cross-check "+action, coopFlip(got, primaryTop), want)
		}
	}
}

func TestCoopObservedCooperativeSourceFrame(t *testing.T) {
	cfg := coopGeomCfg(coopGeomEven, 0)
	const tol = 8.0

	// A corner needs no perpendicular match. Candidates 3 and 2 both occupy the
	// top-left corner and both are 400 wide. The tie goes to the lower id, so 2 wins
	// whatever the candidate order. Candidate 5 is 20 narrower than the old frame,
	// outside the tolerance. Candidate 6 sits to the right of the screen edge.
	oldTopLeft := Rect{0, 600, 400, 200}
	corners := []coopCandidate{
		coopCandidateOf(3, Rect{0, 300, 400, 500}),
		coopCandidateOf(2, Rect{0, 600, 400, 200}),
		coopCandidateOf(5, Rect{0, 600, 380, 200}),
		coopCandidateOf(6, Rect{400, 600, 400, 200}),
	}
	got, ok := coopObservedCooperativeSourceFrame(cfg, "top-left", oldTopLeft, corners, coopGeomScreen, cornerCycleExpansionHorizontal, coopEdgeRight, tol, tol)
	coopGeomCorner(t, "corner source", got, ok, Rect{0, 600, 400, 200})

	// A half also needs its perpendicular span to match. This candidate is the
	// full-width height but spans only the lower 400 points, so it is not the source.
	oldLeft := Rect{0, 0, 500, 800}
	halfMismatch := []coopCandidate{coopCandidateOf(4, Rect{0, 0, 500, 400})}
	{
		_, ok := coopObservedCooperativeSourceFrame(cfg, "left-half", oldLeft, halfMismatch, coopGeomScreen, cornerCycleExpansionHorizontal, coopEdgeRight, tol, tol)
		assert.Falsef(t, ok, "half with a mismatched span was taken as the source")
	}
	halfMatch := []coopCandidate{coopCandidateOf(9, Rect{0, 0, 500, 800})}
	got, ok = coopObservedCooperativeSourceFrame(cfg, "left-half", oldLeft, halfMatch, coopGeomScreen, cornerCycleExpansionHorizontal, coopEdgeRight, tol, tol)
	coopGeomCorner(t, "half source", got, ok, Rect{0, 0, 500, 800})
}

func TestCoopCleanupSourceFrameFallsBackToDepartedCorner(t *testing.T) {
	cfg := coopGeomCfg(coopGeomEven, 0)
	const tol = 8.0

	// The cycle sizes of a horizontal corner are 333, 500 and 666 wide. A width of
	// 400 lies between 333 and 500 (each shifted by 4), so the corner is pinned at
	// its minimum and departs as its old frame.
	oldPinned := Rect{0, 600, 400, 200}
	got, ok := coopCleanupSourceFrame(cfg, "top-left", oldPinned, nil, coopGeomScreen, cornerCycleExpansionHorizontal, coopEdgeRight, tol, tol)
	coopGeomCorner(t, "departed corner", got, ok, oldPinned)

	// A width of 333 is on a cycle size, not between them, so nothing is pinned.
	{
		_, ok := coopCleanupSourceFrame(cfg, "top-left", Rect{0, 600, 333, 200}, nil, coopGeomScreen, cornerCycleExpansionHorizontal, coopEdgeRight, tol, tol)
		assert.Falsef(t, ok, "unpinned corner departed as a minimum-restricted source")
	}

	// A half is never a departed source, even when its width would be pinned.
	{
		_, ok := coopCleanupSourceFrame(cfg, "left-half", Rect{0, 0, 400, 800}, nil, coopGeomScreen, cornerCycleExpansionHorizontal, coopEdgeRight, tol, tol)
		assert.Falsef(t, ok, "half departed as a minimum-restricted source")
	}
}

func TestCoopMinimumRestrictedCleanupTargetFrame(t *testing.T) {
	// Cycle widths for the left half are 333, 500 and 666. A width strictly
	// between 333 and 500, each moved in by 4, is pinned at 333.
	cfg := coopGeomCfg(coopGeomEven, 0)
	const tol = 8.0
	screen := coopGeomScreen
	cases := []struct {
		name     string
		observed Rect
		want     Rect
		ok       bool
	}{
		{"pinned between cycle sizes", Rect{0, 0, 400, 800}, Rect{0, 0, 333, 800}, true},
		// 335 is within 4 of the 333 cycle size, so it is on a cycle boundary and
		// not pinned.
		{"near the minimum", Rect{0, 0, 335, 800}, Rect{}, false},
		{"exactly the minimum", Rect{0, 0, 333, 800}, Rect{}, false},
		{"near the second size", Rect{0, 0, 496, 800}, Rect{}, false},
		{"above the second size", Rect{0, 0, 600, 800}, Rect{}, false},
	}
	for _, tc := range cases {
		got, ok := coopMinimumRestrictedCleanupTargetFrame(cfg, "left-half", tc.observed, screen, cornerCycleExpansionHorizontal, coopEdgeRight, tol)
		if ok != tc.ok {
			assert.Failf(t, "test failure", "%s: ok = %v, want %v", tc.name, ok, tc.ok)
			continue
		}
		if ok {
			coopExpectRect(t, tc.name, got, tc.want)
		}
	}
}

func TestCoopCleanupTargetFrame(t *testing.T) {
	cfg := coopGeomCfg(coopGeomEven, 0)
	const tol = 8.0
	screen := coopGeomScreen
	axis := cornerCycleExpansionHorizontal
	edge := coopEdgeRight
	cases := []struct {
		name         string
		observed     Rect
		cfgChange    func(*coopGeometryConfig)
		candidates   []coopCandidate
		wantOK       bool
		want         Rect
		includeCycle bool
	}{
		// A 600 wide left half is wider than its 500 configured size. The nearest
		// intended target is the 666 cycle size, which is 66 away, rather than the
		// 500 configured size, which is 100 away.
		{name: "wider than configured snaps to nearest cycle", observed: Rect{0, 0, 600, 800},
			wantOK: true, want: Rect{0, 0, 666, 800}, includeCycle: true},
		// 666 is itself a cycle size, so the observed window is already on a
		// cycle and nothing needs to change.
		{name: "already on a cycle size", observed: Rect{0, 0, 666, 800},
			wantOK: false, includeCycle: true},
		// 400 is narrower than the configured size but lies between the smallest
		// cycle size and the second, so it is pinned at 333.
		{name: "pinned below the configured size", observed: Rect{0, 0, 400, 800},
			wantOK: true, want: Rect{0, 0, 333, 800}, includeCycle: true},
		// Without subsequent resizes the only intended target is the configured
		// 500, so the nearest one is 500 and the cycle sizes do not count.
		{name: "subsequent resizes off", observed: Rect{0, 0, 600, 800},
			cfgChange: func(c *coopGeometryConfig) { c.SubsequentResizes = false },
			wantOK:    true, want: Rect{0, 0, 500, 800}, includeCycle: true},
		// A neighbor at the right edge of the observed window that is 333 wide
		// (a size of the adjacent right half) means the window is not a cleanup
		// source. Cleanup is skipped.
		{name: "adjacent smaller neighbor on the cycle", observed: Rect{0, 0, 600, 800},
			candidates: []coopCandidate{coopCandidateOf(4, Rect{600, 0, 333, 800})},
			wantOK:     false, includeCycle: true},
		// A neighbor that is 600 wide is not smaller than the configured size, so
		// the neighbor does not block the cleanup.
		{name: "neighbor not smaller", observed: Rect{0, 0, 600, 800},
			candidates: []coopCandidate{coopCandidateOf(4, Rect{600, 0, 600, 800})},
			wantOK:     true, want: Rect{0, 0, 666, 800}, includeCycle: true},
	}
	for _, tc := range cases {
		c := cfg
		if tc.cfgChange != nil {
			tc.cfgChange(&c)
		}
		got, ok := coopCleanupTargetFrame(c, "left-half", tc.observed, screen, axis, edge, tol, tc.includeCycle, tc.candidates)
		if ok != tc.wantOK {
			assert.Failf(t, "test failure", "%s: ok = %v, want %v (got %+v)", tc.name, ok, tc.wantOK, got)
			continue
		}
		if ok {
			coopExpectRect(t, tc.name, got, tc.want)
		}
	}
}

func TestCoopCleanupDestinationAllowsSourceResize(t *testing.T) {
	cfg := coopGeomCfg(coopGeomEven, 0)
	const tol = 8.0
	screen := coopGeomScreen
	axis := cornerCycleExpansionHorizontal
	edge := coopEdgeRight
	source := Rect{0, 0, 400, 800} // pinned at 400, between cycle sizes 333 and 500

	// A destination that abuts the source's right edge always allows the resize.
	adjacent := Rect{400, 0, 600, 800}
	assert.Truef(t, coopCleanupDestinationAllowsSourceResize(cfg, "left-half", source, Rect{0, 0, 500, 800}, adjacent, screen, axis, edge, tol), "adjacent destination did not allow the resize")

	// A destination that does not abut the source must match the minimum-restricted
	// target, 333 wide, to allow it.
	apart := Rect{500, 0, 500, 800}
	assert.Truef(t, coopCleanupDestinationAllowsSourceResize(cfg, "left-half", source, Rect{0, 0, 333, 800}, apart, screen, axis, edge, tol), "destination matching the minimum target did not allow the resize")
	assert.Falsef(t, coopCleanupDestinationAllowsSourceResize(cfg, "left-half", source, Rect{0, 0, 500, 800}, apart, screen, axis, edge, tol), "destination not matching the minimum target allowed the resize")

	// A source that is not pinned and whose destination is not adjacent cannot resize.
	wide := Rect{0, 0, 600, 800}
	assert.Falsef(t, coopCleanupDestinationAllowsSourceResize(cfg, "left-half", wide, Rect{0, 0, 333, 800}, Rect{700, 0, 300, 800}, screen, axis, edge, tol), "unpinned source with a distant destination allowed the resize")
}

func TestCoopCycleLookAheadTarget(t *testing.T) {
	cfg := coopGeomCfg(coopGeomSplit, 0)
	const tol = 8.0
	screen := coopGeomScreen
	axis := cornerCycleExpansionHorizontal
	edge := coopEdgeRight // the top-left corner on the horizontal axis moves its right edge

	// The top-left corner expands from 333 wide to 500, its 1/2 cycle entry.
	// The top-right neighbor is 400 wide, between the adjacent cycle sizes 333 and
	// 500, and its proposed width after the expansion is 233, which is less than 400.
	// So the neighbor is restricted, and the expansion would be a no-op. The look-ahead
	// skips the 1/2 entry (the requested one) and lands on 2/3, which differs from the old frame.
	old := Rect{0, 600, 333, 200}
	requested := Rect{0, 600, 500, 200}
	neighbor := coopCandidateOf(7, Rect{333, 600, 400, 200})
	got, ok := coopCycleLookAheadTargetForMinimumRestrictedAdjacent(cfg, "top-left", old, requested, screen, []coopCandidate{neighbor}, axis, edge, tol)
	require.Truef(t, ok, "look-ahead found no target")
	coopExpectRect(t, "look-ahead raw", got.rawFrame, Rect{0, 600, 666, 200})
	coopExpectRect(t, "look-ahead gapped", got.gappedFrame, Rect{0, 600, 666, 200})
	assert.Falsef(t, got.skippedFraction != 0.5 || got.targetFraction != 2.0/3, "look-ahead skipped %v to %v, want 0.5 to 2/3", got.skippedFraction, got.targetFraction)
	assert.Equalf(t, uint32(7), got.restrictedAdjacentID, "restricted neighbor = %d, want 7", got.restrictedAdjacentID)

	// A neighbor 300 wide is outside the band between the two smallest adjacent
	// sizes, so it is not restricted and there is no look-ahead.
	free := coopCandidateOf(7, Rect{333, 600, 300, 200})
	{
		_, ok := coopCycleLookAheadTargetForMinimumRestrictedAdjacent(cfg, "top-left", old, requested, screen, []coopCandidate{free}, axis, edge, tol)
		assert.Falsef(t, ok, "unrestricted neighbor produced a look-ahead target")
	}

	// A request that does not expand the focused window produces no look-ahead.
	{
		_, ok := coopCycleLookAheadTargetForMinimumRestrictedAdjacent(cfg, "top-left", old, old, screen, []coopCandidate{neighbor}, axis, edge, tol)
		assert.Falsef(t, ok, "non-expanding request produced a look-ahead target")
	}
}

func TestCoopNearestTargetSize(t *testing.T) {
	axis := cornerCycleExpansionHorizontal
	frames := []Rect{{0, 0, 500, 800}, {0, 0, 666, 800}}
	const tol = 8.0

	// 600 is 100 from 500 and 66 from 666, so 666 is nearest.
	{
		size, ok := coopNearestTargetSize(600, frames, axis, tol)
		assert.Falsef(t, !ok || size != 666, "nearest to 600 = %v, %v; want 666", size, ok)
	}
	// 583 is 83 from each. The earlier frame, 500, keeps the tie.
	{
		size, ok := coopNearestTargetSize(583, frames, axis, tol)
		assert.Falsef(t, !ok || size != 500, "tie at 583 = %v, %v; want the earlier 500", size, ok)
	}
	// Exactly 500 is within the tolerance of the nearest target, so there is nothing
	// to move to.
	{
		_, ok := coopNearestTargetSize(500, frames, axis, tol)
		assert.Falsef(t, ok, "observed 500 on a target returned a size")
	}
	// 496 is 4 from 500, which is within the 8 point tolerance.
	{
		_, ok := coopNearestTargetSize(496, frames, axis, tol)
		assert.Falsef(t, ok, "observed 496 within tolerance returned a size")
	}
	{
		_, ok := coopNearestTargetSize(600, nil, axis, tol)
		assert.Falsef(t, ok, "no frames returned a size")
	}
}

func TestCoopIntendedCleanupTargetFrames(t *testing.T) {
	cfg := coopGeomCfg(coopGeomEven, 0)
	screen := coopGeomScreen
	axis := cornerCycleExpansionHorizontal

	// The configured 500 comes first. Its 1/2 cycle entry is the same frame and
	// is dropped, which leaves 666 and 333.
	frames := coopIntendedCleanupTargetFrames(cfg, "left-half", screen, axis, true)
	want := []Rect{{0, 0, 500, 800}, {0, 0, 666, 800}, {0, 0, 333, 800}}
	require.Lenf(t, frames, len(want), "intended frames = %+v, want %+v", frames, want)
	for i := range want {
		coopExpectRect(t, "intended", frames[i], want[i])
	}
	{
		got := coopIntendedCleanupTargetFrames(cfg, "left-half", screen, axis, false)
		assert.Lenf(t, got, 1, "without cycle targets = %d frames, want 1", len(got))
	}
	off := cfg
	off.SubsequentResizes = false
	{
		got := coopIntendedCleanupTargetFrames(off, "left-half", screen, axis, true)
		assert.Lenf(t, got, 1, "subsequent resizes off = %d frames, want 1", len(got))
	}
}

func TestCoopUniqueSortedSizes(t *testing.T) {
	// Sizes within 1/1000 of an earlier one are dropped. 500.0005 is 0.0005 from
	// 500, so it counts as the same size.
	got := coopUniqueSortedSizes([]float64{666, 500, 333, 500.0005, 666})
	want := []float64{333, 500, 666}
	require.Lenf(t, got, len(want), "unique sizes = %v, want %v", got, want)
	for i := range want {
		if got[i] != want[i] {
			assert.Failf(t, "test failure", "unique sizes[%d] = %v, want %v", i, got[i], want[i])
		}
	}
	{
		got := coopUniqueSortedSizes(nil)
		assert.Lenf(t, got, 0, "unique sizes of nothing = %v", got)
	}
}

func TestCoopAdjacentCycleActionTable(t *testing.T) {
	cases := []struct {
		action string
		edge   coopMovedEdge
		want   string
		ok     bool
	}{
		{"left-half", coopEdgeRight, "right-half", true},
		{"right-half", coopEdgeLeft, "left-half", true},
		{"top-half", coopEdgeBottom, "bottom-half", true},
		{"bottom-half", coopEdgeTop, "top-half", true},
		{"top-left", coopEdgeRight, "top-right", true},
		{"top-left", coopEdgeBottom, "bottom-left", true},
		{"top-right", coopEdgeLeft, "top-left", true},
		{"top-right", coopEdgeBottom, "bottom-right", true},
		{"bottom-left", coopEdgeRight, "bottom-right", true},
		{"bottom-left", coopEdgeTop, "top-left", true},
		{"bottom-right", coopEdgeLeft, "bottom-left", true},
		{"bottom-right", coopEdgeTop, "top-right", true},
		// A half's own edge has no neighbor on the same side.
		{"left-half", coopEdgeLeft, "", false},
		{"top-half", coopEdgeTop, "", false},
		{"maximize", coopEdgeRight, "", false},
	}
	for _, tc := range cases {
		got, ok := coopAdjacentCycleAction(tc.action, tc.edge)
		assert.Falsef(t, ok != tc.ok || got != tc.want, "coopAdjacentCycleAction(%s, %d) = %q, %v; want %q, %v", tc.action, tc.edge, got, ok, tc.want, tc.ok)
	}
}

func TestCoopAdjacentAxisSize(t *testing.T) {
	focused := Rect{0, 600, 500, 200}
	neighbor := Rect{333, 600, 400, 200}
	// The neighbor's far edge is at 733. Past the focused window's right edge (500)
	// it extends 233, and a gap of 10 takes 10 more off.
	noGap := coopGeomCfg(coopGeomEven, 0)
	{
		got := coopAdjacentAxisSize(noGap, neighbor, focused, coopEdgeRight)
		assert.Equalf(t, float64(233), got, "right, no gap = %v, want 233", got)
	}
	gapped := coopGeomCfg(coopGeomEven, 10)
	{
		got := coopAdjacentAxisSize(gapped, neighbor, focused, coopEdgeRight)
		assert.Equalf(t, float64(223), got, "right, gap 10 = %v, want 223", got)
	}
	// A neighbor that ends inside the focused window clamps to zero.
	inside := Rect{0, 600, 300, 200}
	{
		got := coopAdjacentAxisSize(noGap, inside, focused, coopEdgeRight)
		assert.Equalf(t, float64(0), got, "neighbor inside clamps to %v, want 0", got)
	}
	// On the left, a neighbor at x 0 that starts 390 short of the focused window's
	// left edge less the gap of 10 gives 390.
	focusedRight := Rect{400, 0, 600, 800}
	leftNeighbor := Rect{0, 0, 100, 800}
	{
		got := coopAdjacentAxisSize(gapped, leftNeighbor, focusedRight, coopEdgeLeft)
		assert.Equalf(t, float64(390), got, "left, gap 10 = %v, want 390", got)
	}
}

func TestCoopFrameOccupiesSourceFor(t *testing.T) {
	cfg := coopGeomCfg(coopGeomEven, 10)
	screen := coopGeomScreen
	const tol = 8.0
	cases := []struct {
		name   string
		frame  Rect
		action string
		want   bool
	}{
		// A bottom half sits on the bottom edge at 0, or at the gap inset of 10.
		{"bottom half at gap inset", Rect{10, 10, 980, 380}, "bottom-half", true},
		{"bottom half on the edge", Rect{0, 0, 1000, 400}, "bottom-half", true},
		{"bottom half in the middle", Rect{0, 300, 1000, 400}, "bottom-half", false},
		// The top-left corner needs its left edge at 0 or 10 and its top at 800 or
		// 790. 790 is 10 below the top, past the tolerance of 8, but matches the gap
		// inset exactly.
		{"top-left corner at gap inset", Rect{10, 410, 490, 380}, "top-left", true},
		{"top-left corner pushed right", Rect{400, 410, 600, 390}, "top-left", false},
		{"off screen", Rect{2000, 0, 100, 100}, "bottom-half", false},
		{"null frame", coopNullRect(), "bottom-half", false},
		{"not an action", Rect{0, 0, 1000, 800}, "maximize", false},
	}
	for _, tc := range cases {
		{
			got := coopFrameOccupiesSourceFor(cfg, tc.frame, tc.action, screen, tol)
			assert.Equalf(t, tc.want, got, "%s: occupies = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCoopFrameResizedToSize(t *testing.T) {
	screen := coopGeomScreen
	cases := []struct {
		name  string
		frame Rect
		axis  int
		edge  coopMovedEdge
		size  float64
		want  Rect
	}{
		// The left edge moves to keep the right edge at 1000 and the width at 500.
		{"left edge moves", Rect{400, 0, 600, 800}, cornerCycleExpansionHorizontal, coopEdgeLeft, 500, Rect{500, 0, 500, 800}},
		// A size beyond the screen width is clamped to it.
		{"clamped to the screen", Rect{400, 0, 600, 800}, cornerCycleExpansionHorizontal, coopEdgeLeft, 1200, Rect{0, 0, 1000, 800}},
		// A negative size is treated as zero, so the left edge sits on the right edge.
		{"negative is zero", Rect{400, 0, 600, 800}, cornerCycleExpansionHorizontal, coopEdgeLeft, -5, Rect{1000, 0, 0, 800}},
		{"right edge moves", Rect{0, 0, 600, 800}, cornerCycleExpansionHorizontal, coopEdgeRight, 666, Rect{0, 0, 666, 800}},
		// The bottom edge is minY, so its moved origin keeps the top at maxY, which is 400.
		{"bottom edge moves", Rect{0, 100, 800, 300}, cornerCycleExpansionVertical, coopEdgeBottom, 200, Rect{0, 200, 800, 200}},
		{"top edge clamps to height", Rect{0, 0, 800, 300}, cornerCycleExpansionVertical, coopEdgeTop, 900, Rect{0, 0, 800, 800}},
	}
	for _, tc := range cases {
		got := coopFrameResizedToSize(tc.frame, tc.axis, tc.edge, tc.size, screen)
		coopExpectRect(t, tc.name, got, tc.want)
	}
}

func TestCoopMovedEdgeMatchesAndSourceOrdering(t *testing.T) {
	assert.Falsef(t, !coopMovedEdgeMatches(cornerCycleExpansionHorizontal, coopEdgeLeft) || coopMovedEdgeMatches(cornerCycleExpansionHorizontal, coopEdgeTop), "horizontal axis pairing is wrong")
	assert.Falsef(t, !coopMovedEdgeMatches(cornerCycleExpansionVertical, coopEdgeBottom) || coopMovedEdgeMatches(cornerCycleExpansionVertical, coopEdgeRight), "vertical axis pairing is wrong")
	// Sizes are read raw, as upstream reads them, so a negative height is kept.
	{
		got := coopFrameAxisSize(Rect{0, 0, 10, -20}, cornerCycleExpansionVertical)
		assert.Equalf(t, float64(-20), got, "raw height = %v, want -20", got)
	}
}

func TestCoopGeometryConfigSplitIsUsedPerScreen(t *testing.T) {
	// The config carries the split of one screen. The same action on another
	// screen takes that screen's split, so the caller must pass the split for each.
	cfg := coopGeomCfg(sideSplit{horizontal: 0.25, vertical: 0.5}, 0)
	got, ok := coopConfiguredActionFrame(cfg, "left-half", Rect{0, 0, 1000, 800})
	coopGeomCorner(t, "quarter split", got, ok, Rect{0, 0, 250, 800})
	other := coopGeomCfg(sideSplit{horizontal: 0.75, vertical: 0.5}, 0)
	got, ok = coopConfiguredActionFrame(other, "left-half", Rect{0, 0, 1000, 800})
	coopGeomCorner(t, "three quarter split", got, ok, Rect{0, 0, 750, 800})
}
