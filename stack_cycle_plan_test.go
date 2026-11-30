package main

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stackTestSizeFilter returns a size tolerance for the optional size filter,
// since the planner takes a pointer and a constant has no address.
func stackTestSizeFilter() *float64 {
	size := float64(stackSizeTolerance)
	return &size
}

func TestStackCascadeRangeClamps(t *testing.T) {
	tests := []struct {
		name       string
		offsetSize float64
		maxCascade int
		want       float64
	}{
		{"zero offset floors to one point", 0, 3, 1*3 + stackCycleTolerance},
		{"zero cascade floors to one step", 11, 0, 11*1 + stackCycleTolerance},
		{"cascade clamps to five steps", 11, 9, 11*5 + stackCycleTolerance},
		{"in-range cascade is used as is", 11, 3, 11*3 + stackCycleTolerance},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := stackCascadeRange(tt.offsetSize, tt.maxCascade, stackCycleTolerance)
				assert.Equalf(t, tt.want, got, "stackCascadeRange(%v, %d) = %v, want %v", tt.offsetSize, tt.maxCascade, got, tt.want)
			}
		})
	}
}

func TestStackIsSameSize(t *testing.T) {
	reference := Rect{Width: 100, Height: 100}
	tests := []struct {
		name  string
		frame Rect
		want  bool
	}{
		{"identical", Rect{Width: 100, Height: 100}, true},
		{"both dimensions at tolerance", Rect{Width: 124, Height: 76}, true},
		{"width one past tolerance", Rect{Width: 125, Height: 100}, false},
		{"height one past tolerance", Rect{Width: 100, Height: 75}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := stackIsSameSize(tt.frame, reference, float64(stackSizeTolerance))
				assert.Equalf(t, tt.want, got, "stackIsSameSize(%v) = %v, want %v", tt.frame, got, tt.want)
			}
		})
	}
}

func TestStackClusterIndicesBoundaries(t *testing.T) {
	anchor := Point{X: 100, Y: 100}
	const cascadeRange, tolerance = 30.0, 4.0
	tests := []struct {
		name   string
		origin Point
		want   bool
	}{
		{"at anchor", Point{100, 100}, true},
		{"dx equal to negative tolerance is included", Point{96, 100}, true},
		{"dx just below negative tolerance is excluded", Point{95.9, 100}, false},
		{"dx equal to cascade range is included", Point{130, 100}, true},
		{"dx just past cascade range is excluded", Point{130.1, 100}, false},
		{"dy equal to negative cascade range is included", Point{100, 70}, true},
		{"dy just past negative cascade range is excluded", Point{100, 69.9}, false},
		{"dy equal to positive cascade range is included", Point{100, 130}, true},
		{"dy just past positive cascade range is excluded", Point{100, 130.1}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stackClusterIndices(anchor, []Point{tt.origin}, cascadeRange, tolerance)
			assert.Truef(t, (len(got) == 1) == (tt.want), "stackClusterIndices(%v) = %v, want included=%v", tt.origin, got, tt.want)
		})
	}
}

func TestStackAnchorPicksDensestCluster(t *testing.T) {
	const cascadeRange, tolerance = 30.0, 4.0
	// Window 1 sits in a two-window cluster anchored at window 0 and in a
	// four-window cluster anchored at (20, 0). The denser one wins even though
	// its anchor comes later.
	frames := []Rect{
		{X: 0, Y: 0, Width: 100, Height: 100},
		{X: 20, Y: 0, Width: 100, Height: 100},
		{X: 40, Y: 0, Width: 100, Height: 100},
		{X: 40, Y: 0, Width: 100, Height: 100},
		{X: 40, Y: 0, Width: 100, Height: 100},
	}
	got, ok := stackAnchor(1, frames, cascadeRange, tolerance, nil)
	want := Rect{X: 20, Y: 0, Width: 100, Height: 100}
	assert.Falsef(t, !ok || got != want, "stackAnchor(1) = %v, %v; want %v", got, ok, want)
}

func TestStackAnchorTieGoesToEarliest(t *testing.T) {
	const cascadeRange, tolerance = 30.0, 4.0
	// Window 1 is in a two-window cluster at each of (0, 0) and (30, 0).
	frames := []Rect{
		{X: 0, Y: 0, Width: 100, Height: 100},
		{X: 30, Y: 0, Width: 100, Height: 100},
		{X: 60, Y: 0, Width: 100, Height: 100},
	}
	got, ok := stackAnchor(1, frames, cascadeRange, tolerance, nil)
	want := Rect{X: 0, Y: 0, Width: 100, Height: 100}
	assert.Falsef(t, !ok || got != want, "stackAnchor(1) = %v, %v; want %v", got, ok, want)
}

func TestStackAnchorSameSizeFilterExcludesDenserOtherSize(t *testing.T) {
	const cascadeRange, tolerance = 30.0, 4.0
	// Window 0 is a 100-point window at (20, 0). Two much larger windows share
	// the origin (0, 0), where they would cluster with it without the filter.
	frames := []Rect{
		{X: 20, Y: 0, Width: 100, Height: 100},
		{X: 0, Y: 0, Width: 1000, Height: 1000},
		{X: 0, Y: 0, Width: 1000, Height: 1000},
	}
	want := Rect{X: 20, Y: 0, Width: 100, Height: 100}

	got, ok := stackAnchor(0, frames, cascadeRange, tolerance, stackTestSizeFilter())
	assert.Falsef(t, !ok || got != want, "same-size stackAnchor(0) = %v, %v; want %v", got, ok, want)

	unfiltered, ok := stackAnchor(0, frames, cascadeRange, tolerance, nil)
	assert.Falsef(t, !ok || unfiltered.X != 0, "unfiltered stackAnchor(0) = %v, %v; want origin (0, 0)", unfiltered, ok)
}

func TestStackAnchorOutOfRange(t *testing.T) {
	frames := []Rect{{Width: 100, Height: 100}}
	for _, member := range []int{-1, 1} {
		{
			_, ok := stackAnchor(member, frames, 30, 4, nil)
			assert.Falsef(t, ok, "stackAnchor(%d) ok = true, want false", member)
		}
	}
}

func TestStackMembersWithAndWithoutSizeTolerance(t *testing.T) {
	const cascadeRange, tolerance = 30.0, 4.0
	// Window 0 is a half, window 1 a maximized window sharing its corner, and
	// window 2 a half cascaded from it.
	frames := []Rect{
		{X: 0, Y: 0, Width: 500, Height: 500},
		{X: 0, Y: 0, Width: 1000, Height: 1000},
		{X: 11, Y: 11, Width: 500, Height: 500},
	}
	anchor := Rect{X: 0, Y: 0, Width: 500, Height: 500}

	tests := []struct {
		name string
		size *float64
		want []int
	}{
		{"without size filter the maximized window is a member", nil, []int{0, 1, 2}},
		{"with size filter the maximized window is excluded", stackTestSizeFilter(), []int{0, 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := stackMembers(anchor, frames, cascadeRange, tolerance, tt.size)
				assert.Equalf(t, tt.want, got, "stackMembers = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStackCycleTarget(t *testing.T) {
	const a, b, c, d stackWindowID = 1, 2, 3, 4
	tests := []struct {
		name         string
		stack        []stackWindowID
		from         stackWindowID
		previousRing []stackWindowID
		forward      bool
		wantTarget   stackWindowID
		wantRing     []stackWindowID
		wantOK       bool
	}{
		{"fewer than two windows", []stackWindowID{a}, a, nil, true, 0, nil, false},
		{"empty stack", nil, a, nil, true, 0, nil, false},
		{"forward from front raises the back", []stackWindowID{a, b, c}, a, nil, true, c, []stackWindowID{a, b, c}, true},
		{"forward steps to the window behind", []stackWindowID{a, b, c}, c, nil, true, b, []stackWindowID{a, b, c}, true},
		{"forward from second raises the front", []stackWindowID{a, b, c}, b, nil, true, a, []stackWindowID{a, b, c}, true},
		{"backward from front raises the second", []stackWindowID{a, b, c}, a, nil, false, b, []stackWindowID{a, b, c}, true},
		{"backward steps on", []stackWindowID{a, b, c}, b, nil, false, c, []stackWindowID{a, b, c}, true},
		{"backward wraps to the front", []stackWindowID{a, b, c}, c, nil, false, a, []stackWindowID{a, b, c}, true},
		{"from outside the ring", []stackWindowID{a, b, c}, d, nil, true, 0, nil, false},
		{"previous ring reused when set and count match", []stackWindowID{c, a, b}, c, []stackWindowID{a, b, c}, true, b, []stackWindowID{a, b, c}, true},
		{"previous ring reset when count differs", []stackWindowID{a, b, c}, a, []stackWindowID{a, b}, true, c, []stackWindowID{a, b, c}, true},
		{"previous ring reset when set differs", []stackWindowID{a, b, c}, a, []stackWindowID{a, b, d}, true, c, []stackWindowID{a, b, c}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target, ring, ok := stackCycleTarget(tt.stack, tt.from, tt.previousRing, tt.forward)
			require.Equalf(t, tt.wantOK, ok, "ok = %v, want %v", ok, tt.wantOK)
			if !ok {
				return
			}
			assert.Falsef(t, target != tt.wantTarget || !slices.Equal(ring, tt.wantRing), "target, ring = %d, %v; want %d, %v", target, ring, tt.wantTarget, tt.wantRing)
		})
	}
}

func TestStackNextSession(t *testing.T) {
	const a, b, c, d, e stackWindowID = 1, 2, 3, 4, 5
	prevAnchor := Rect{X: 0, Y: 0, Width: 300, Height: 200}
	freshAnchor := Rect{X: 500, Y: 500, Width: 300, Height: 200}

	// stacks maps an anchor's origin to the stack found there. Anything else
	// is empty, so a lookup at the wrong anchor is visible in the result.
	stacks := func(stack []stackWindowID) func(Rect) []stackWindowID {
		return func(anchor Rect) []stackWindowID {
			if anchor == prevAnchor {
				return stack
			}
			if anchor == freshAnchor {
				return []stackWindowID{d, e}
			}
			return nil
		}
	}

	t.Run("fresh session", func(t *testing.T) {
		got := stackNextSession(a, freshAnchor, nil, true, false, func(Rect) []stackWindowID { return []stackWindowID{a, b, c} })
		want := &stackCycleSession{Anchor: freshAnchor, Ring: []stackWindowID{a, b, c}, Cursor: c}
		assert.Falsef(t, got == nil || !slices.Equal(got.Ring, want.Ring) || got.Cursor != want.Cursor || got.Anchor != want.Anchor, "fresh session = %+v, want %+v", got, want)
	})

	t.Run("continuing session keeps previous anchor and steps from cursor", func(t *testing.T) {
		previous := &stackCycleSession{Anchor: prevAnchor, Ring: []stackWindowID{a, b, c}, Cursor: c}
		got := stackNextSession(c, freshAnchor, previous, true, false, stacks([]stackWindowID{c, a, b}))
		assert.Falsef(t, got == nil || got.Anchor != prevAnchor || got.Cursor != b || !slices.Equal(got.Ring, []stackWindowID{a, b, c}), "continuing session = %+v, want anchor %v cursor %d", got, prevAnchor, b)
	})

	t.Run("cursor gone continues from focused", func(t *testing.T) {
		// b was the last chosen but has left the stack, so the walk starts from
		// the focused c. The stack's set changed, so the ring is reset to it.
		previous := &stackCycleSession{Anchor: prevAnchor, Ring: []stackWindowID{a, b, c}, Cursor: b}
		got := stackNextSession(c, freshAnchor, previous, true, false, stacks([]stackWindowID{c, a}))
		assert.Falsef(t, got == nil || got.Cursor != a || !slices.Equal(got.Ring, []stackWindowID{c, a}), "cursor gone session = %+v, want cursor %d", got, a)
	})

	t.Run("hand-raised window is skipped when no raise is in flight", func(t *testing.T) {
		// The walk from cursor c reaches b, which the user just raised by hand.
		previous := &stackCycleSession{Anchor: prevAnchor, Ring: []stackWindowID{a, b, c}, Cursor: c}
		got := stackNextSession(b, freshAnchor, previous, true, false, stacks([]stackWindowID{b, c, a}))
		assert.Falsef(t, got == nil || got.Cursor != a, "skipped session = %+v, want cursor %d", got, a)
	})

	t.Run("no skip while a raise is in flight", func(t *testing.T) {
		previous := &stackCycleSession{Anchor: prevAnchor, Ring: []stackWindowID{a, b, c}, Cursor: c}
		got := stackNextSession(b, freshAnchor, previous, true, true, stacks([]stackWindowID{b, c, a}))
		assert.Falsef(t, got == nil || got.Cursor != b, "in-flight session = %+v, want cursor %d", got, b)
	})

	t.Run("focused outside previous ring starts fresh", func(t *testing.T) {
		previous := &stackCycleSession{Anchor: prevAnchor, Ring: []stackWindowID{a, b, c}, Cursor: b}
		got := stackNextSession(d, freshAnchor, previous, true, false, stacks([]stackWindowID{a, b, c}))
		assert.Falsef(t, got == nil || got.Anchor != freshAnchor || got.Cursor != e || !slices.Equal(got.Ring, []stackWindowID{d, e}), "fresh-after-outside session = %+v, want anchor %v cursor %d", got, freshAnchor, e)
	})

	t.Run("lone window has no session", func(t *testing.T) {
		{
			got := stackNextSession(a, freshAnchor, nil, true, false, func(Rect) []stackWindowID { return []stackWindowID{a} })
			assert.Nilf(t, got, "lone window session = %+v, want nil", got)
		}
	})
}

func TestStackSessionFocus(t *testing.T) {
	const a, b stackWindowID = 1, 2
	t.Run("focused window counts as itself", func(t *testing.T) {
		called := false
		got, ok := stackSessionFocus(a, true, func() []stackWindowID { called = true; return []stackWindowID{b} })
		assert.Falsef(t, !ok || got != a || called, "focused = %d, %v (stack called %v); want %d, true without calling stack", got, ok, called, a)
	})
	t.Run("unfocused window counts as its stack's front", func(t *testing.T) {
		got, ok := stackSessionFocus(a, false, func() []stackWindowID { return []stackWindowID{b, a} })
		assert.Falsef(t, !ok || got != b, "unfocused = %d, %v; want %d, true", got, ok, b)
	})
	t.Run("unfocused window with an empty stack has no focus", func(t *testing.T) {
		{
			got, ok := stackSessionFocus(a, false, func() []stackWindowID { return nil })
			assert.Falsef(t, ok, "empty stack focus = %d, true; want false", got)
		}
	})
}

// stackTestRaise returns windows with the one whose id is front moved to the
// front, the rest keeping their order. A raise reshuffles the z-order this way.
func stackTestRaise(windows []stackCycleWindow, front stackWindowID) []stackCycleWindow {
	raised := make([]stackCycleWindow, 0, len(windows))
	for _, window := range windows {
		if window.ID == front {
			raised = append([]stackCycleWindow{window}, raised...)
		} else {
			raised = append(raised, window)
		}
	}
	return raised
}

func TestPlanStackCycleCyclesThreeCascadedWindows(t *testing.T) {
	// Three windows cascaded at 11-point offsets. A and C share a process, so
	// the ring's PIDs must be deduplicated.
	order := []stackCycleWindow{
		{ID: 1, PID: 10, Frame: Rect{X: 0, Y: 0, Width: 300, Height: 200}},
		{ID: 2, PID: 20, Frame: Rect{X: 11, Y: 11, Width: 300, Height: 200}},
		{ID: 3, PID: 10, Frame: Rect{X: 22, Y: 22, Width: 300, Height: 200}},
	}
	focused := stackWindowID(1)
	var previous *stackCycleSession

	// Each press raises its target, so the target becomes front for the next.
	wantTargets := []stackWindowID{3, 2, 1}
	for press, want := range wantTargets {
		next, target, pids, ok := planStackCycle(stackCyclePlanRequest{Forward: true, Windows: order, Focused: focused, WindowIsFocused: true, Shape: stackCycleShape{OffsetSize: 11, MaxCascade: 3}, Previous: previous})
		require.Truef(t, ok, "press %d: ok = false", press+1)
		assert.Equalf(t, want, target.ID, "press %d: target = %d, want %d", press+1, target.ID, want)
		assert.Equalf(t, []int{10, 20}, pids, "press %d: ringPIDs = %v, want [10 20]", press+1, pids)
		order = stackTestRaise(order, target.ID)
		focused = target.ID
		previous = next
	}
}

func TestPlanStackCycleFailures(t *testing.T) {
	windows := []stackCycleWindow{
		{ID: 1, PID: 10, Frame: Rect{X: 0, Y: 0, Width: 300, Height: 200}},
		{ID: 2, PID: 20, Frame: Rect{X: 11, Y: 11, Width: 300, Height: 200}},
	}
	tests := []struct {
		name    string
		windows []stackCycleWindow
		focused stackWindowID
	}{
		{"focused window not in list", windows, 99},
		{"focused window alone", windows[:1], 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next, _, _, ok := planStackCycle(stackCyclePlanRequest{Forward: true, Windows: tt.windows, Focused: tt.focused, WindowIsFocused: true, Shape: stackCycleShape{OffsetSize: 11, MaxCascade: 3}})
			assert.Falsef(t, ok || next != nil, "ok = %v, next = %+v; want false, nil", ok, next)
		})
	}
}

func TestPlanStackCycleSameSizeOnlyExcludesOtherSizes(t *testing.T) {
	// C is a much larger window cascaded from the same corner. Limited to one
	// size it is out of the stack, so the walk goes from A to B only.
	windows := []stackCycleWindow{
		{ID: 1, PID: 10, Frame: Rect{X: 0, Y: 0, Width: 300, Height: 200}},
		{ID: 2, PID: 20, Frame: Rect{X: 11, Y: 11, Width: 300, Height: 200}},
		{ID: 3, PID: 30, Frame: Rect{X: 22, Y: 22, Width: 900, Height: 900}},
	}
	tests := []struct {
		name       string
		sameSize   bool
		wantTarget stackWindowID
	}{
		{"any size walks to the back window", false, 3},
		{"same size walks to the same-size window", true, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, target, _, ok := planStackCycle(stackCyclePlanRequest{Forward: true, Windows: windows, Focused: 1, WindowIsFocused: true, Shape: stackCycleShape{OffsetSize: 11, MaxCascade: 3, SameSizeOnly: tt.sameSize}})
			assert.Falsef(t, !ok || target.ID != tt.wantTarget, "target = %d, ok = %v; want %d", target.ID, ok, tt.wantTarget)
		})
	}
}
