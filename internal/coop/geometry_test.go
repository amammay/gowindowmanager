package coop

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Frames in these tests are upstream's y-up space unless a test says it flips
// them. The screen is 1000 by 800 at the origin, so its top edge is y = 800.
// Expected values are derived by hand from CooperativeResizeCoordinator.swift.
// Where a value is not obvious, the case says why.

var geomScreen = Rect{X: 0, Y: 0, Width: 1000, Height: 800}

// geomCfg returns a config with the default cycle selection (1/2, 2/3, 1/3,
// in cycling order), the horizontal corner axis, and subsequent resizes on.
func geomCfg(split Split, gap float64) GeometryConfig {
	return GeometryConfig{
		Split:             split,
		CycleFractions:    []float64{0.5, 2.0 / 3, 1.0 / 3},
		CornerAxis:        ExpansionHorizontal,
		GapSize:           gap,
		SubsequentResizes: true,
	}
}

// geomSplit is a split of 40 percent of the width on the left and 25 percent
// of the height at the top. Its left half is 400 wide, its top half 200 tall,
// and its right and bottom shares are the complements.
var geomSplit = Split{Horizontal: 0.4, Vertical: 0.25}

// GeomEven is the even split, under which the configured halves and corners
// are half the screen.
var GeomEven = Split{Horizontal: 0.5, Vertical: 0.5}

func geomCorner(t *testing.T, name string, got Rect, ok bool, want Rect) {
	t.Helper()
	require.Truef(t, ok, "%s: got no frame, want %+v", name, want)
	expectRect(t, name, got, want)
}

func TestCoopAxisSideAndMovedEdgeTables(t *testing.T) {
	type row struct {
		action     string
		cornerAxis int
		axis       int
		side       side
		edge       MovedEdge
	}
	horizontal := ExpansionHorizontal
	vertical := ExpansionVertical
	rows := []row{
		{"left-half", horizontal, ExpansionHorizontal, sideLeft, edgeRight},
		{"right-half", horizontal, ExpansionHorizontal, sideRight, edgeLeft},
		{"top-half", horizontal, ExpansionVertical, sideTop, edgeBottom},
		{"bottom-half", horizontal, ExpansionVertical, sideBottom, edgeTop},
		// A corner anchors to its horizontal side when the corner axis is
		// horizontal, so its moved edge is the horizontal one.
		{"top-left", horizontal, horizontal, sideLeft, edgeRight},
		{"top-right", horizontal, horizontal, sideRight, edgeLeft},
		{"bottom-left", horizontal, horizontal, sideLeft, edgeRight},
		{"bottom-right", horizontal, horizontal, sideRight, edgeLeft},
		// With a vertical corner axis the vertical side is the anchor instead.
		{"top-left", vertical, vertical, sideTop, edgeBottom},
		{"top-right", vertical, vertical, sideTop, edgeBottom},
		{"bottom-left", vertical, vertical, sideBottom, edgeTop},
		{"bottom-right", vertical, vertical, sideBottom, edgeTop},
	}
	landscape, portrait := Rect{X: 0, Y: 0, Width: 1600, Height: 900}, Rect{X: 0, Y: 0, Width: 900, Height: 1600}
	for _, r := range rows {
		cfg := GeometryConfig{CornerAxis: r.cornerAxis}
		axis, ok := AxisFor(r.action, cfg, landscape)
		assert.Falsef(t, !ok || axis != r.axis, "AxisFor(%s, corner %d) = %d, %v; want %d", r.action, r.cornerAxis, axis, ok, r.axis)
		{
			portraitAxis, _ := AxisFor(r.action, cfg, portrait)
			assert.Equalf(t, axis, portraitAxis, "AxisFor(%s, corner %d) on a portrait screen = %d; want %d", r.action, r.cornerAxis, portraitAxis, axis)
		}
		side, ok := sideFor(r.action, axis)
		assert.Falsef(t, !ok || side != r.side, "sideFor(%s, corner %d) = %d, %v; want %d", r.action, r.cornerAxis, side, ok, r.side)
		edge, ok := MovedEdgeFor(r.action, axis)
		assert.Falsef(t, !ok || edge != r.edge, "MovedEdgeFor(%s, corner %d) = %d, %v; want %d", r.action, r.cornerAxis, edge, ok, r.edge)
	}

	// The display orientation mode (#1962) resolves per screen: a corner
	// expands horizontally on a landscape screen and vertically on a portrait
	// or square one, and its moved edge follows that axis. Halves keep theirs.
	orientation := GeometryConfig{CornerAxis: ExpansionDisplayOrientation}
	for _, tc := range []struct {
		action string
		screen Rect
		axis   int
		edge   MovedEdge
	}{
		{"top-left", landscape, horizontal, edgeRight},
		{"bottom-right", landscape, horizontal, edgeLeft},
		{"top-left", portrait, vertical, edgeBottom},
		{"bottom-right", portrait, vertical, edgeTop},
		{"top-right", Rect{X: 0, Y: 0, Width: 1000, Height: 1000}, vertical, edgeBottom},
		{"left-half", portrait, horizontal, edgeRight},
		{"top-half", landscape, vertical, edgeBottom},
	} {
		t.Run(tc.action, func(t *testing.T) {
			axis, ok := AxisFor(tc.action, orientation, tc.screen)
			assert.Falsef(t, !ok || axis != tc.axis, "AxisFor(%s, orientation, %v) = %d, %v; want %d", tc.action, tc.screen, axis, ok, tc.axis)
			{
				edge, ok := MovedEdgeFor(tc.action, axis)
				assert.Falsef(t, !ok || edge != tc.edge, "MovedEdgeFor(%s, %d) = %d, %v; want %d", tc.action, axis, edge, ok, tc.edge)
			}
		})
	}

	cfg := GeometryConfig{CornerAxis: horizontal}
	for _, action := range []string{"maximize", "center", "left-third", ""} {
		{
			_, ok := AxisFor(action, cfg, landscape)
			assert.Falsef(t, ok, "AxisFor(%q) reported an axis", action)
		}
		{
			_, ok := sideFor(action, horizontal)
			assert.Falsef(t, ok, "sideFor(%q) reported a side", action)
		}
		{
			_, ok := MovedEdgeFor(action, horizontal)
			assert.Falsef(t, ok, "MovedEdgeFor(%q) reported a moved edge", action)
		}
		assert.Falsef(t, IsCornerAction(action), "IsCornerAction(%q) = true", action)
	}
	for _, action := range []string{"top-left", "top-right", "bottom-left", "bottom-right"} {
		assert.Truef(t, IsCornerAction(action), "IsCornerAction(%q) = false", action)
	}
	assert.Falsef(t, IsCornerAction("left-half"), "IsCornerAction(left-half) = true")
}

func TestCoopAllowsResizeBySource(t *testing.T) {
	// Upstream resizes cooperatively only for a keyboard shortcut and for
	// drag-to-snap. Menu items, URL and one-shot commands, title bar actions and
	// new-window placements do not.
	want := map[Source]bool{
		SourceKeyboardShortcut: true,
		SourceDragToSnap:       true,
		SourceMenuItem:         false,
		SourceURL:              false,
		SourceTitleBar:         false,
		SourceNewWindow:        false,
	}
	for source, allowed := range want {
		{
			got := AllowsResize(source)
			assert.Equalf(t, allowed, got, "AllowsResize(%d) = %v, want %v", source, got, allowed)
		}
	}
}

func TestCoopConfiguredActionFramesWithoutGaps(t *testing.T) {
	cfg := geomCfg(geomSplit, 0)
	// Width 1000 and height 800 with the 40/60 horizontal split and the
	// 25/75 vertical split. A trailing side takes the complement of its ratio.
	cases := map[string]Rect{
		"left-half":    {X: 0, Y: 0, Width: 400, Height: 800},
		"right-half":   {X: 400, Y: 0, Width: 600, Height: 800},
		"top-half":     {X: 0, Y: 600, Width: 1000, Height: 200},
		"bottom-half":  {X: 0, Y: 0, Width: 1000, Height: 600},
		"top-left":     {X: 0, Y: 600, Width: 400, Height: 200},
		"top-right":    {X: 400, Y: 600, Width: 600, Height: 200},
		"bottom-left":  {X: 0, Y: 0, Width: 400, Height: 600},
		"bottom-right": {X: 400, Y: 0, Width: 600, Height: 600},
	}
	for action, want := range cases {
		got, ok := ConfiguredActionFrame(cfg, action, geomScreen)
		geomCorner(t, "configured "+action, got, ok, want)
	}
	{
		_, ok := ConfiguredActionFrame(cfg, "maximize", geomScreen)
		assert.Falsef(t, ok, "configured maximize returned a frame")
	}
}

func TestCoopConfiguredActionFramesWithGaps(t *testing.T) {
	cfg := geomCfg(geomSplit, 10)
	// Each gapped frame is the configured frame inset by 10 on every side. A
	// shared edge then grows back by 5, which is half the gap, so a neighbor
	// across the shared edge sees a full 10 point gap. Shared edges come from
	// WindowAction.gapSharedEdge: left-half shares its right edge, top-left shares
	// its bottom and right edges, and so on.
	cases := map[string]Rect{
		"left-half":    {X: 10, Y: 10, Width: 385, Height: 780},
		"right-half":   {X: 405, Y: 10, Width: 585, Height: 780},
		"top-half":     {X: 10, Y: 605, Width: 980, Height: 185},
		"bottom-half":  {X: 10, Y: 10, Width: 980, Height: 585},
		"top-left":     {X: 10, Y: 605, Width: 385, Height: 185},
		"bottom-right": {X: 405, Y: 10, Width: 585, Height: 585},
	}
	for action, want := range cases {
		got, ok := ConfiguredActionFrame(cfg, action, geomScreen)
		require.Truef(t, ok, "configured %s: no frame", action)
		geomCorner(t, "gapped "+action, gappedFrame(cfg, got, action), true, want)
	}

	// With skipGapTopEdge a top edge that is not shared runs to the screen's top
	// edge. The top half shares only its bottom edge, so its top moves up a full
	// gap to y 800.
	skip := cfg
	skip.SkipGapTopEdge = true
	topHalf, _ := ConfiguredActionFrame(skip, "top-half", geomScreen)
	gapped := gappedFrame(skip, topHalf, "top-half")
	geomCorner(t, "skip-top top-half", gapped, true, Rect{X: 10, Y: 605, Width: 980, Height: 195})
	if gapped.MaxY() != geomScreen.MaxY() {
		assert.Failf(t, "test failure", "skip-top top-half top = %v, want the screen top %v", gapped.MaxY(), geomScreen.MaxY())
	}

	// A non-gap action is returned unchanged, even with a gap configured.
	plain := Rect{X: 0, Y: 0, Width: 500, Height: 800}
	expectRect(t, "maximize gap", gappedFrame(cfg, plain, "maximize"), plain)
}

func TestCoopCycleTargetFramesPerCornerAndAxis(t *testing.T) {
	cfg := geomCfg(geomSplit, 0)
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
		{"top-left horizontal", "top-left", ExpansionHorizontal, []cycle{
			{0.5, Rect{X: 0, Y: 600, Width: 500, Height: 200}},
			{2.0 / 3, Rect{X: 0, Y: 600, Width: 666, Height: 200}},
			{1.0 / 3, Rect{X: 0, Y: 600, Width: 333, Height: 200}},
		}},
		// Top-left on the vertical axis: the height cycles and the width keeps the
		// 40 percent left split (400 wide). The height is anchored to the top, so
		// its origin moves as the height changes.
		{"top-left vertical", "top-left", ExpansionVertical, []cycle{
			{0.5, Rect{X: 0, Y: 400, Width: 400, Height: 400}},
			{2.0 / 3, Rect{X: 0, Y: 267, Width: 400, Height: 533}},
			{1.0 / 3, Rect{X: 0, Y: 534, Width: 400, Height: 266}},
		}},
		{"bottom-right horizontal", "bottom-right", ExpansionHorizontal, []cycle{
			{0.5, Rect{X: 500, Y: 0, Width: 500, Height: 600}},
			{2.0 / 3, Rect{X: 334, Y: 0, Width: 666, Height: 600}},
			{1.0 / 3, Rect{X: 667, Y: 0, Width: 333, Height: 600}},
		}},
		// The half cycles use the even fraction of the screen. Upstream does not
		// apply the configured split to the 1/2 entry here, so the left half at 1/2 is
		// 500 wide, not the 400 of the configured split.
		{"left-half", "left-half", ExpansionHorizontal, []cycle{
			{0.5, Rect{X: 0, Y: 0, Width: 500, Height: 800}},
			{2.0 / 3, Rect{X: 0, Y: 0, Width: 666, Height: 800}},
			{1.0 / 3, Rect{X: 0, Y: 0, Width: 333, Height: 800}},
		}},
		{"right-half", "right-half", ExpansionHorizontal, []cycle{
			{0.5, Rect{X: 500, Y: 0, Width: 500, Height: 800}},
			{2.0 / 3, Rect{X: 334, Y: 0, Width: 666, Height: 800}},
			{1.0 / 3, Rect{X: 667, Y: 0, Width: 333, Height: 800}},
		}},
		{"top-half", "top-half", ExpansionVertical, []cycle{
			{0.5, Rect{X: 0, Y: 400, Width: 1000, Height: 400}},
			{2.0 / 3, Rect{X: 0, Y: 267, Width: 1000, Height: 533}},
			{1.0 / 3, Rect{X: 0, Y: 534, Width: 1000, Height: 266}},
		}},
		{"bottom-half", "bottom-half", ExpansionVertical, []cycle{
			{0.5, Rect{X: 0, Y: 0, Width: 1000, Height: 400}},
			{2.0 / 3, Rect{X: 0, Y: 0, Width: 1000, Height: 533}},
			{1.0 / 3, Rect{X: 0, Y: 0, Width: 1000, Height: 266}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg
			// The corner's expansion axis comes from the case, not the default.
			c.CornerAxis = tc.axis
			frames := cycleTargetFrames(c, tc.action, geomScreen, tc.axis)
			require.Lenf(t, frames, len(tc.want), "%s: %d frames, want %d", tc.name, len(frames), len(tc.want))
			for i, w := range tc.want {
				if frames[i].fraction != w.fraction {
					assert.Failf(t, "test failure", "%s[%d] fraction = %v, want %v", tc.name, i, frames[i].fraction, w.fraction)
				}
				expectRect(t, tc.name, frames[i].gappedFrame, w.want)
			}
		})
	}

	{
		got := cycleTargetFrames(cfg, "maximize", geomScreen, ExpansionHorizontal)
		assert.Emptyf(t, got, "maximize has %d cycle frames, want none", len(got))
	}

	// A gap insets each cycle frame the same way as the configured one. The
	// half at 1/2 is 500 wide, shares its right edge, and so becomes 485 wide.
	gapped := geomCfg(geomSplit, 10)
	frames := cycleTargetFrames(gapped, "left-half", geomScreen, ExpansionHorizontal)
	expectRect(t, "gapped 1/2 left-half", frames[0].gappedFrame, Rect{X: 10, Y: 10, Width: 485, Height: 780})
}

func TestCoopCycleFractionsSetOrder(t *testing.T) {
	// The cycle frames follow the fraction order of the config, which is the
	// cycling order. A selection of 1/3 then 1/2 cycles in that order.
	cfg := geomCfg(geomSplit, 0)
	cfg.CycleFractions = []float64{1.0 / 3, 0.5}
	frames := cycleTargetFrames(cfg, "left-half", geomScreen, ExpansionHorizontal)
	require.Falsef(t, len(frames) != 2 || frames[0].fraction != 1.0/3 || frames[1].fraction != 0.5, "cycle order = %+v, want 1/3 then 1/2", frames)
	copied := sortedCycleFractions(cfg)
	copied[0] = 99
	assert.Equalf(t, float64(1.0/3), cfg.CycleFractions[0], "sortedCycleFractions returned an alias of the config")
}

func TestCoopObservedCooperativeSourceFrame(t *testing.T) {
	cfg := geomCfg(GeomEven, 0)
	const tol = 8.0

	corner := CleanupGeometry{Config: cfg, Action: "top-left", Screen: geomScreen, Axis: ExpansionHorizontal, MovedEdge: edgeRight, Tolerance: tol}
	half := corner
	half.Action = "left-half"

	// A corner needs no perpendicular match. Candidates 3 and 2 both occupy the
	// top-left corner and both are 400 wide. The tie goes to the lower id, so 2 wins
	// whatever the candidate order. Candidate 5 is 20 narrower than the old frame,
	// outside the tolerance. Candidate 6 sits to the right of the screen edge.
	oldTopLeft := Rect{X: 0, Y: 600, Width: 400, Height: 200}
	corners := []Candidate{
		candidateOf(3, Rect{X: 0, Y: 300, Width: 400, Height: 500}),
		candidateOf(2, Rect{X: 0, Y: 600, Width: 400, Height: 200}),
		candidateOf(5, Rect{X: 0, Y: 600, Width: 380, Height: 200}),
		candidateOf(6, Rect{X: 400, Y: 600, Width: 400, Height: 200}),
	}
	got, ok := observedCooperativeSourceFrame(corner, oldTopLeft, corners, tol)
	geomCorner(t, "corner source", got, ok, Rect{X: 0, Y: 600, Width: 400, Height: 200})

	// A half also needs its perpendicular span to match. This candidate is the
	// full-width height but spans only the lower 400 points, so it is not the source.
	oldLeft := Rect{X: 0, Y: 0, Width: 500, Height: 800}
	halfMismatch := []Candidate{candidateOf(4, Rect{X: 0, Y: 0, Width: 500, Height: 400})}
	{
		_, ok := observedCooperativeSourceFrame(half, oldLeft, halfMismatch, tol)
		assert.Falsef(t, ok, "half with a mismatched span was taken as the source")
	}
	halfMatch := []Candidate{candidateOf(9, Rect{X: 0, Y: 0, Width: 500, Height: 800})}
	got, ok = observedCooperativeSourceFrame(half, oldLeft, halfMatch, tol)
	geomCorner(t, "half source", got, ok, Rect{X: 0, Y: 0, Width: 500, Height: 800})
}

func TestCoopCleanupSourceFrameFallsBackToDepartedCorner(t *testing.T) {
	cfg := geomCfg(GeomEven, 0)
	const tol = 8.0
	corner := CleanupGeometry{Config: cfg, Action: "top-left", Screen: geomScreen, Axis: ExpansionHorizontal, MovedEdge: edgeRight, Tolerance: tol}
	half := corner
	half.Action = "left-half"

	// The cycle sizes of a horizontal corner are 333, 500 and 666 wide. A width of
	// 400 lies between 333 and 500 (each shifted by 4), so the corner is pinned at
	// its minimum and departs as its old frame.
	oldPinned := Rect{X: 0, Y: 600, Width: 400, Height: 200}
	got, ok := CleanupSourceFrame(corner, oldPinned, nil, tol)
	geomCorner(t, "departed corner", got, ok, oldPinned)

	// A width of 333 is on a cycle size, not between them, so nothing is pinned.
	{
		_, ok := CleanupSourceFrame(corner, Rect{X: 0, Y: 600, Width: 333, Height: 200}, nil, tol)
		assert.Falsef(t, ok, "unpinned corner departed as a minimum-restricted source")
	}

	// A half is never a departed source, even when its width would be pinned.
	{
		_, ok := CleanupSourceFrame(half, Rect{X: 0, Y: 0, Width: 400, Height: 800}, nil, tol)
		assert.Falsef(t, ok, "half departed as a minimum-restricted source")
	}
}

func TestCoopMinimumRestrictedCleanupTargetFrame(t *testing.T) {
	// Cycle widths for the left half are 333, 500 and 666. A width strictly
	// between 333 and 500, each moved in by 4, is pinned at 333.
	cfg := geomCfg(GeomEven, 0)
	screen := geomScreen
	cases := []struct {
		name     string
		observed Rect
		want     Rect
		ok       bool
	}{
		{"pinned between cycle sizes", Rect{X: 0, Y: 0, Width: 400, Height: 800}, Rect{X: 0, Y: 0, Width: 333, Height: 800}, true},
		// 335 is within 4 of the 333 cycle size, so it is on a cycle boundary and
		// not pinned.
		{"near the minimum", Rect{X: 0, Y: 0, Width: 335, Height: 800}, Rect{}, false},
		{"exactly the minimum", Rect{X: 0, Y: 0, Width: 333, Height: 800}, Rect{}, false},
		{"near the second size", Rect{X: 0, Y: 0, Width: 496, Height: 800}, Rect{}, false},
		{"above the second size", Rect{X: 0, Y: 0, Width: 600, Height: 800}, Rect{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := minimumRestrictedCleanupTargetFrame(CleanupGeometry{Config: cfg, Action: "left-half", Screen: screen, Axis: ExpansionHorizontal, MovedEdge: edgeRight, Tolerance: 0}, tc.observed)
			if ok != tc.ok {
				assert.Failf(t, "test failure", "%s: ok = %v, want %v", tc.name, ok, tc.ok)
				return
			}
			if ok {
				expectRect(t, tc.name, got, tc.want)
			}
		})
	}
}

func TestCoopCleanupTargetFrame(t *testing.T) {
	cfg := geomCfg(GeomEven, 0)
	const tol = 8.0
	screen := geomScreen
	axis := ExpansionHorizontal
	edge := edgeRight
	cases := []struct {
		name         string
		observed     Rect
		cfgChange    func(*GeometryConfig)
		candidates   []Candidate
		wantOK       bool
		want         Rect
		includeCycle bool
	}{
		// A 600 wide left half is wider than its 500 configured size. The nearest
		// intended target is the 666 cycle size, which is 66 away, rather than the
		// 500 configured size, which is 100 away.
		{name: "wider than configured snaps to nearest cycle", observed: Rect{X: 0, Y: 0, Width: 600, Height: 800},
			wantOK: true, want: Rect{X: 0, Y: 0, Width: 666, Height: 800}, includeCycle: true},
		// 666 is itself a cycle size, so the observed window is already on a
		// cycle and nothing needs to change.
		{name: "already on a cycle size", observed: Rect{X: 0, Y: 0, Width: 666, Height: 800},
			wantOK: false, includeCycle: true},
		// 400 is narrower than the configured size but lies between the smallest
		// cycle size and the second, so it is pinned at 333.
		{name: "pinned below the configured size", observed: Rect{X: 0, Y: 0, Width: 400, Height: 800},
			wantOK: true, want: Rect{X: 0, Y: 0, Width: 333, Height: 800}, includeCycle: true},
		// Without subsequent resizes the only intended target is the configured
		// 500, so the nearest one is 500 and the cycle sizes do not count.
		{name: "subsequent resizes off", observed: Rect{X: 0, Y: 0, Width: 600, Height: 800},
			cfgChange: func(c *GeometryConfig) { c.SubsequentResizes = false },
			wantOK:    true, want: Rect{X: 0, Y: 0, Width: 500, Height: 800}, includeCycle: true},
		// A neighbor at the right edge of the observed window that is 333 wide
		// (a size of the adjacent right half) means the window is not a cleanup
		// source. Cleanup is skipped.
		{name: "adjacent smaller neighbor on the cycle", observed: Rect{X: 0, Y: 0, Width: 600, Height: 800},
			candidates: []Candidate{candidateOf(4, Rect{X: 600, Y: 0, Width: 333, Height: 800})},
			wantOK:     false, includeCycle: true},
		// A neighbor that is 600 wide is not smaller than the configured size, so
		// the neighbor does not block the cleanup.
		{name: "neighbor not smaller", observed: Rect{X: 0, Y: 0, Width: 600, Height: 800},
			candidates: []Candidate{candidateOf(4, Rect{X: 600, Y: 0, Width: 600, Height: 800})},
			wantOK:     true, want: Rect{X: 0, Y: 0, Width: 666, Height: 800}, includeCycle: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg
			if tc.cfgChange != nil {
				tc.cfgChange(&c)
			}
			got, ok := CleanupTargetFrame(CleanupGeometry{Config: c, Action: "left-half", Screen: screen, Axis: axis, MovedEdge: edge, Tolerance: tol}, tc.observed, tc.includeCycle, tc.candidates)
			if ok != tc.wantOK {
				assert.Failf(t, "test failure", "%s: ok = %v, want %v (got %+v)", tc.name, ok, tc.wantOK, got)
				return
			}
			if ok {
				expectRect(t, tc.name, got, tc.want)
			}
		})
	}
}

func TestCoopCleanupDestinationAllowsSourceResize(t *testing.T) {
	cfg := geomCfg(GeomEven, 0)
	const tol = 8.0
	g := CleanupGeometry{Config: cfg, Action: "left-half", Screen: geomScreen, Axis: ExpansionHorizontal, MovedEdge: edgeRight, Tolerance: tol}
	source := Rect{X: 0, Y: 0, Width: 400, Height: 800} // pinned at 400, between cycle sizes 333 and 500

	// A destination that abuts the source's right edge always allows the resize.
	adjacent := Rect{X: 400, Y: 0, Width: 600, Height: 800}
	assert.Truef(t, CleanupDestinationAllowsSourceResize(g, source, Rect{X: 0, Y: 0, Width: 500, Height: 800}, adjacent), "adjacent destination did not allow the resize")

	// A destination that does not abut the source must match the minimum-restricted
	// target, 333 wide, to allow it.
	apart := Rect{X: 500, Y: 0, Width: 500, Height: 800}
	assert.Truef(t, CleanupDestinationAllowsSourceResize(g, source, Rect{X: 0, Y: 0, Width: 333, Height: 800}, apart), "destination matching the minimum target did not allow the resize")
	assert.Falsef(t, CleanupDestinationAllowsSourceResize(g, source, Rect{X: 0, Y: 0, Width: 500, Height: 800}, apart), "destination not matching the minimum target allowed the resize")

	// A source that is not pinned and whose destination is not adjacent cannot resize.
	wide := Rect{X: 0, Y: 0, Width: 600, Height: 800}
	assert.Falsef(t, CleanupDestinationAllowsSourceResize(g, wide, Rect{X: 0, Y: 0, Width: 333, Height: 800}, Rect{X: 700, Y: 0, Width: 300, Height: 800}), "unpinned source with a distant destination allowed the resize")
}

func TestCoopCycleLookAheadTarget(t *testing.T) {
	cfg := geomCfg(geomSplit, 0)
	const tol = 8.0
	screen := geomScreen
	axis := ExpansionHorizontal
	edge := edgeRight // the top-left corner on the horizontal axis moves its right edge

	// The top-left corner expands from 333 wide to 500, its 1/2 cycle entry.
	// The top-right neighbor is 400 wide, between the adjacent cycle sizes 333 and
	// 500, and its proposed width after the expansion is 233, which is less than 400.
	// So the neighbor is restricted, and the expansion would be a no-op. The look-ahead
	// skips the 1/2 entry (the requested one) and lands on 2/3, which differs from the old frame.
	old := Rect{X: 0, Y: 600, Width: 333, Height: 200}
	requested := Rect{X: 0, Y: 600, Width: 500, Height: 200}
	neighbor := candidateOf(7, Rect{X: 333, Y: 600, Width: 400, Height: 200})
	got, ok := CycleLookAheadTargetForMinimumRestrictedAdjacent(LookAheadRequest{Config: cfg, Action: "top-left", OldFocused: old, Requested: requested, Screen: screen, Candidates: []Candidate{neighbor}, Axis: axis, MovedEdge: edge, Tolerance: tol})
	require.Truef(t, ok, "look-ahead found no target")
	expectRect(t, "look-ahead raw", got.RawFrame, Rect{X: 0, Y: 600, Width: 666, Height: 200})
	expectRect(t, "look-ahead gapped", got.GappedFrame, Rect{X: 0, Y: 600, Width: 666, Height: 200})
	assert.Falsef(t, got.SkippedFraction != 0.5 || got.TargetFraction != 2.0/3, "look-ahead skipped %v to %v, want 0.5 to 2/3", got.SkippedFraction, got.TargetFraction)
	assert.Equalf(t, uint32(7), got.RestrictedAdjacentID, "restricted neighbor = %d, want 7", got.RestrictedAdjacentID)

	// A neighbor 300 wide is outside the band between the two smallest adjacent
	// sizes, so it is not restricted and there is no look-ahead.
	free := candidateOf(7, Rect{X: 333, Y: 600, Width: 300, Height: 200})
	{
		_, ok := CycleLookAheadTargetForMinimumRestrictedAdjacent(LookAheadRequest{Config: cfg, Action: "top-left", OldFocused: old, Requested: requested, Screen: screen, Candidates: []Candidate{free}, Axis: axis, MovedEdge: edge, Tolerance: tol})
		assert.Falsef(t, ok, "unrestricted neighbor produced a look-ahead target")
	}

	// A request that does not expand the focused window produces no look-ahead.
	{
		_, ok := CycleLookAheadTargetForMinimumRestrictedAdjacent(LookAheadRequest{Config: cfg, Action: "top-left", OldFocused: old, Requested: old, Screen: screen, Candidates: []Candidate{neighbor}, Axis: axis, MovedEdge: edge, Tolerance: tol})
		assert.Falsef(t, ok, "non-expanding request produced a look-ahead target")
	}
}

func TestCoopNearestTargetSize(t *testing.T) {
	axis := ExpansionHorizontal
	frames := []Rect{{X: 0, Y: 0, Width: 500, Height: 800}, {X: 0, Y: 0, Width: 666, Height: 800}}
	const tol = 8.0

	// 600 is 100 from 500 and 66 from 666, so 666 is nearest.
	{
		size, ok := nearestTargetSize(600, frames, axis, tol)
		assert.Falsef(t, !ok || size != 666, "nearest to 600 = %v, %v; want 666", size, ok)
	}
	// 583 is 83 from each. The earlier frame, 500, keeps the tie.
	{
		size, ok := nearestTargetSize(583, frames, axis, tol)
		assert.Falsef(t, !ok || size != 500, "tie at 583 = %v, %v; want the earlier 500", size, ok)
	}
	// Exactly 500 is within the tolerance of the nearest target, so there is nothing
	// to move to.
	{
		_, ok := nearestTargetSize(500, frames, axis, tol)
		assert.Falsef(t, ok, "observed 500 on a target returned a size")
	}
	// 496 is 4 from 500, which is within the 8 point tolerance.
	{
		_, ok := nearestTargetSize(496, frames, axis, tol)
		assert.Falsef(t, ok, "observed 496 within tolerance returned a size")
	}
	{
		_, ok := nearestTargetSize(600, nil, axis, tol)
		assert.Falsef(t, ok, "no frames returned a size")
	}
}

func TestCoopIntendedCleanupTargetFrames(t *testing.T) {
	cfg := geomCfg(GeomEven, 0)
	screen := geomScreen
	axis := ExpansionHorizontal

	// The configured 500 comes first. Its 1/2 cycle entry is the same frame and
	// is dropped, which leaves 666 and 333.
	frames := intendedCleanupTargetFrames(cfg, "left-half", screen, axis, true)
	want := []Rect{{X: 0, Y: 0, Width: 500, Height: 800}, {X: 0, Y: 0, Width: 666, Height: 800}, {X: 0, Y: 0, Width: 333, Height: 800}}
	require.Lenf(t, frames, len(want), "intended frames = %+v, want %+v", frames, want)
	for i := range want {
		expectRect(t, "intended", frames[i], want[i])
	}
	{
		got := intendedCleanupTargetFrames(cfg, "left-half", screen, axis, false)
		assert.Lenf(t, got, 1, "without cycle targets = %d frames, want 1", len(got))
	}
	off := cfg
	off.SubsequentResizes = false
	{
		got := intendedCleanupTargetFrames(off, "left-half", screen, axis, true)
		assert.Lenf(t, got, 1, "subsequent resizes off = %d frames, want 1", len(got))
	}
}

func TestCoopUniqueSortedSizes(t *testing.T) {
	// Sizes within 1/1000 of an earlier one are dropped. 500.0005 is 0.0005 from
	// 500, so it counts as the same size.
	got := uniqueSortedSizes([]float64{666, 500, 333, 500.0005, 666})
	want := []float64{333, 500, 666}
	require.Lenf(t, got, len(want), "unique sizes = %v, want %v", got, want)
	for i := range want {
		if got[i] != want[i] {
			assert.Failf(t, "test failure", "unique sizes[%d] = %v, want %v", i, got[i], want[i])
		}
	}
	{
		got := uniqueSortedSizes(nil)
		assert.Emptyf(t, got, "unique sizes of nothing = %v", got)
	}
}

func TestCoopAdjacentCycleActionTable(t *testing.T) {
	cases := []struct {
		action string
		edge   MovedEdge
		want   string
		ok     bool
	}{
		{"left-half", edgeRight, "right-half", true},
		{"right-half", edgeLeft, "left-half", true},
		{"top-half", edgeBottom, "bottom-half", true},
		{"bottom-half", edgeTop, "top-half", true},
		{"top-left", edgeRight, "top-right", true},
		{"top-left", edgeBottom, "bottom-left", true},
		{"top-right", edgeLeft, "top-left", true},
		{"top-right", edgeBottom, "bottom-right", true},
		{"bottom-left", edgeRight, "bottom-right", true},
		{"bottom-left", edgeTop, "top-left", true},
		{"bottom-right", edgeLeft, "bottom-left", true},
		{"bottom-right", edgeTop, "top-right", true},
		// A half's own edge has no neighbor on the same side.
		{"left-half", edgeLeft, "", false},
		{"top-half", edgeTop, "", false},
		{"maximize", edgeRight, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			got, ok := AdjacentCycleAction(tc.action, tc.edge)
			assert.Falsef(t, ok != tc.ok || got != tc.want, "AdjacentCycleAction(%s, %d) = %q, %v; want %q, %v", tc.action, tc.edge, got, ok, tc.want, tc.ok)
		})
	}
}

func TestCoopAdjacentAxisSize(t *testing.T) {
	focused := Rect{X: 0, Y: 600, Width: 500, Height: 200}
	neighbor := Rect{X: 333, Y: 600, Width: 400, Height: 200}
	// The neighbor's far edge is at 733. Past the focused window's right edge (500)
	// it extends 233, and a gap of 10 takes 10 more off.
	noGap := geomCfg(GeomEven, 0)
	{
		got := adjacentAxisSize(noGap, neighbor, focused, edgeRight)
		assert.Equalf(t, float64(233), got, "right, no gap = %v, want 233", got)
	}
	gapped := geomCfg(GeomEven, 10)
	{
		got := adjacentAxisSize(gapped, neighbor, focused, edgeRight)
		assert.Equalf(t, float64(223), got, "right, gap 10 = %v, want 223", got)
	}
	// A neighbor that ends inside the focused window clamps to zero.
	inside := Rect{X: 0, Y: 600, Width: 300, Height: 200}
	{
		got := adjacentAxisSize(noGap, inside, focused, edgeRight)
		assert.Equalf(t, float64(0), got, "neighbor inside clamps to %v, want 0", got)
	}
	// On the left, a neighbor at x 0 that starts 390 short of the focused window's
	// left edge less the gap of 10 gives 390.
	focusedRight := Rect{X: 400, Y: 0, Width: 600, Height: 800}
	leftNeighbor := Rect{X: 0, Y: 0, Width: 100, Height: 800}
	{
		got := adjacentAxisSize(gapped, leftNeighbor, focusedRight, edgeLeft)
		assert.Equalf(t, float64(390), got, "left, gap 10 = %v, want 390", got)
	}
}

func TestCoopFrameOccupiesSourceFor(t *testing.T) {
	cfg := geomCfg(GeomEven, 10)
	screen := geomScreen
	const tol = 8.0
	cases := []struct {
		name   string
		frame  Rect
		action string
		want   bool
	}{
		// A bottom half sits on the bottom edge at 0, or at the gap inset of 10.
		{"bottom half at gap inset", Rect{X: 10, Y: 10, Width: 980, Height: 380}, "bottom-half", true},
		{"bottom half on the edge", Rect{X: 0, Y: 0, Width: 1000, Height: 400}, "bottom-half", true},
		{"bottom half in the middle", Rect{X: 0, Y: 300, Width: 1000, Height: 400}, "bottom-half", false},
		// The top-left corner needs its left edge at 0 or 10 and its top at 800 or
		// 790. 790 is 10 below the top, past the tolerance of 8, but matches the gap
		// inset exactly.
		{"top-left corner at gap inset", Rect{X: 10, Y: 410, Width: 490, Height: 380}, "top-left", true},
		{"top-left corner pushed right", Rect{X: 400, Y: 410, Width: 600, Height: 390}, "top-left", false},
		{"off screen", Rect{X: 2000, Y: 0, Width: 100, Height: 100}, "bottom-half", false},
		{"null frame", geometry.NullRect(), "bottom-half", false},
		{"not an action", Rect{X: 0, Y: 0, Width: 1000, Height: 800}, "maximize", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := frameOccupiesSourceFor(cfg, tc.frame, tc.action, screen, tol)
				assert.Equalf(t, tc.want, got, "%s: occupies = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestCoopFrameResizedToSize(t *testing.T) {
	screen := geomScreen
	cases := []struct {
		name  string
		frame Rect
		axis  int
		edge  MovedEdge
		size  float64
		want  Rect
	}{
		// The left edge moves to keep the right edge at 1000 and the width at 500.
		{"left edge moves", Rect{X: 400, Y: 0, Width: 600, Height: 800}, ExpansionHorizontal, edgeLeft, 500, Rect{X: 500, Y: 0, Width: 500, Height: 800}},
		// A size beyond the screen width is clamped to it.
		{"clamped to the screen", Rect{X: 400, Y: 0, Width: 600, Height: 800}, ExpansionHorizontal, edgeLeft, 1200, Rect{X: 0, Y: 0, Width: 1000, Height: 800}},
		// A negative size is treated as zero, so the left edge sits on the right edge.
		{"negative is zero", Rect{X: 400, Y: 0, Width: 600, Height: 800}, ExpansionHorizontal, edgeLeft, -5, Rect{X: 1000, Y: 0, Width: 0, Height: 800}},
		{"right edge moves", Rect{X: 0, Y: 0, Width: 600, Height: 800}, ExpansionHorizontal, edgeRight, 666, Rect{X: 0, Y: 0, Width: 666, Height: 800}},
		// The bottom edge is minY, so its moved origin keeps the top at maxY, which is 400.
		{"bottom edge moves", Rect{X: 0, Y: 100, Width: 800, Height: 300}, ExpansionVertical, edgeBottom, 200, Rect{X: 0, Y: 200, Width: 800, Height: 200}},
		{"top edge clamps to height", Rect{X: 0, Y: 0, Width: 800, Height: 300}, ExpansionVertical, edgeTop, 900, Rect{X: 0, Y: 0, Width: 800, Height: 800}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := frameResizedToSize(tc.frame, tc.axis, tc.edge, tc.size, screen)
			expectRect(t, tc.name, got, tc.want)
		})
	}
}

func TestCoopMovedEdgeMatchesAndSourceOrdering(t *testing.T) {
	assert.Falsef(t, !movedEdgeMatches(ExpansionHorizontal, edgeLeft) || movedEdgeMatches(ExpansionHorizontal, edgeTop), "horizontal axis pairing is wrong")
	assert.Falsef(t, !movedEdgeMatches(ExpansionVertical, edgeBottom) || movedEdgeMatches(ExpansionVertical, edgeRight), "vertical axis pairing is wrong")
	// Sizes are read raw, as upstream reads them, so a negative height is kept.
	{
		got := frameAxisSize(Rect{X: 0, Y: 0, Width: 10, Height: -20}, ExpansionVertical)
		assert.Equalf(t, float64(-20), got, "raw height = %v, want -20", got)
	}
}

func TestCoopGeometryConfigSplitIsUsedPerScreen(t *testing.T) {
	// The config carries the split of one screen. The same action on another
	// screen takes that screen's split, so the caller must pass the split for each.
	cfg := geomCfg(Split{Horizontal: 0.25, Vertical: 0.5}, 0)
	got, ok := ConfiguredActionFrame(cfg, "left-half", Rect{X: 0, Y: 0, Width: 1000, Height: 800})
	geomCorner(t, "quarter split", got, ok, Rect{X: 0, Y: 0, Width: 250, Height: 800})
	other := geomCfg(Split{Horizontal: 0.75, Vertical: 0.5}, 0)
	got, ok = ConfiguredActionFrame(other, "left-half", Rect{X: 0, Y: 0, Width: 1000, Height: 800})
	geomCorner(t, "three quarter split", got, ok, Rect{X: 0, Y: 0, Width: 750, Height: 800})
}
