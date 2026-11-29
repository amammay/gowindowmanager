package main

import (
	"errors"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// overlapScreen is a 1000 by 800 visible frame whose primary display is the same
// size, so top-left and AppKit coordinates differ only by the flip.
var overlapScreen = Rect{0, 0, 1000, 800}

const overlapPrimaryHeight = 800

func overlapOffsetOf(rect Rect, windows []overlapWindow, offset float64, maxCascade int) Rect {
	return applyOverlapOffset(rect, 1, true, overlapScreen, windows, overlapPrimaryHeight, offset, maxCascade)
}

func TestOverlapOffsetAppliesOnExactOverlap(t *testing.T) {
	placed := Rect{0, 0, 500, 400}
	// The window underneath sits at the same top-left corner, so the placement is offset
	// by one step to the right. The step is not taken up the screen, since the window is
	// flush with the top edge and has no room there.
	got := overlapOffsetOf(placed, []overlapWindow{{ID: 2, Frame: placed}}, 11, 1)
	{
		want := (Rect{11, 0, 500, 400})
		require.Equalf(t, want, got, "got %+v, want %+v", got, want)
	}
}

func TestOverlapOffsetMovesUpWhenBottomHasNoRoom(t *testing.T) {
	// A bottom-left placement has room above it in AppKit space, so the step moves it up
	// the screen, as upstream does, and the same step moves it right.
	placed := Rect{0, 400, 500, 400}
	got := overlapOffsetOf(placed, []overlapWindow{{ID: 2, Frame: placed}}, 11, 1)
	{
		want := (Rect{11, 389, 500, 400})
		require.Equalf(t, want, got, "got %+v, want %+v", got, want)
	}
}

func TestOverlapOffsetCascadesPastSeveralWindows(t *testing.T) {
	placed := Rect{0, 0, 300, 300}
	stack := []overlapWindow{
		{ID: 2, Frame: Rect{0, 0, 300, 300}},
		{ID: 3, Frame: Rect{11, 0, 300, 300}},
		{ID: 4, Frame: Rect{22, 0, 300, 300}},
	}
	{
		got := overlapOffsetOf(placed, stack, 11, 3)
		require.Equalf(t, Rect{33, 0, 300, 300}, got, "three steps: got %+v, want X 33", got)
	}
	{
		got := overlapOffsetOf(placed, stack, 11, 1)
		require.Equalf(t, Rect{11, 0, 300, 300}, got, "one step: got %+v, want X 11", got)
	}
}

func TestOverlapOffsetMaxCascadeIsClampedToFive(t *testing.T) {
	placed := Rect{0, 0, 200, 200}
	var stack []overlapWindow
	for i := range 8 {
		stack = append(stack, overlapWindow{ID: stackWindowID(10 + i), Frame: Rect{float64(11 * i), 0, 200, 200}})
	}
	// Every step is occupied up to x = 77, so the cascade stops at five steps even though
	// the setting asks for nine.
	{
		got := overlapOffsetOf(placed, stack, 11, 9)
		require.Equalf(t, float64(55), got.X, "max cascade 9: X = %v, want 55", got.X)
	}
	// A count below one is clamped to one.
	{
		got := overlapOffsetOf(placed, stack, 11, 0)
		require.Equalf(t, float64(11), got.X, "max cascade 0: X = %v, want 11", got.X)
	}
}

func TestOverlapOffsetClampsToScreenEdge(t *testing.T) {
	// Flush against the right edge there is no room to the right, so the x step is
	// dropped; the window still moves up because it has room above.
	placed := Rect{490, 400, 510, 400}
	got := overlapOffsetOf(placed, []overlapWindow{{ID: 2, Frame: placed}}, 11, 1)
	{
		want := (Rect{490, 389, 510, 400})
		require.Equalf(t, want, got, "right edge: got %+v, want %+v", got, want)
	}
	// Once the cascade reaches the far edge it stops rather than pushing past it.
	stack := []overlapWindow{
		{ID: 2, Frame: Rect{480, 0, 500, 400}},
		{ID: 3, Frame: Rect{491, 0, 509, 400}},
	}
	{
		got := overlapOffsetOf(Rect{480, 0, 500, 400}, stack, 11, 5)
		require.Equalf(t, Rect{491, 0, 500, 400}, got, "far edge: got %+v, want X 491", got)
	}
}

func TestOverlapOffsetNoRoomLeavesRect(t *testing.T) {
	// A window flush against the top-right corner has no room on either axis.
	placed := Rect{500, 0, 500, 800}
	stack := []overlapWindow{{ID: 2, Frame: placed}}
	{
		got := overlapOffsetOf(placed, stack, 11, 1)
		require.Equalf(t, placed, got, "no room: got %+v, want %+v", got, placed)
	}
}

func TestOverlapOffsetWithoutOverlapLeavesRect(t *testing.T) {
	placed := Rect{0, 0, 500, 400}
	stack := []overlapWindow{{ID: 2, Frame: Rect{100, 0, 300, 300}}}
	{
		got := overlapOffsetOf(placed, stack, 11, 1)
		require.Equalf(t, placed, got, "no overlap: got %+v, want %+v", got, placed)
	}
}

func TestOverlapOffsetIgnoresOwnWindow(t *testing.T) {
	placed := Rect{0, 0, 500, 400}
	stack := []overlapWindow{{ID: 1, Frame: placed}}
	{
		got := overlapOffsetOf(placed, stack, 11, 1)
		require.Equalf(t, placed, got, "own window counted: got %+v", got)
	}
}

func TestOverlapOffsetNeedsFocusedWindowID(t *testing.T) {
	placed := Rect{0, 0, 500, 400}
	stack := []overlapWindow{{ID: 2, Frame: placed}}
	{
		got := applyOverlapOffset(placed, 0, false, overlapScreen, stack, overlapPrimaryHeight, 11, 1)
		require.Equalf(t, placed, got, "unknown window id: got %+v", got)
	}
	{
		got := applyOverlapOffset(placed, 1, true, overlapScreen, stack, overlapPrimaryHeight, 0, 1)
		require.Equalf(t, placed, got, "zero offset size: got %+v", got)
	}
}

func TestOverlapOffsetTolerance(t *testing.T) {
	placed := Rect{0, 0, 500, 400}
	near := []overlapWindow{{ID: 2, Frame: Rect{3, 0, 500, 400}}}
	{
		got := overlapOffsetOf(placed, near, 11, 1)
		require.NotEqual(t, placed, got, "a corner 3 points away should count as an overlap")
	}
	far := []overlapWindow{{ID: 2, Frame: Rect{5, 0, 500, 400}}}
	{
		got := overlapOffsetOf(placed, far, 11, 1)
		require.Equalf(t, placed, got, "a corner 5 points away should not count: got %+v", got)
	}
}

func TestOverlapOffsetIgnoresWindowsOffScreen(t *testing.T) {
	// A window that only touches the screen along an edge is on another display.
	placed := Rect{0, 0, 500, 400}
	stack := []overlapWindow{{ID: 2, Frame: Rect{1000, 0, 500, 400}}}
	{
		got := overlapOffsetOf(placed, stack, 11, 1)
		require.Equalf(t, placed, got, "window on another display counted: got %+v", got)
	}
	require.False(t, !overlapIntersects(Rect{0, 0, 10, 10}, Rect{5, 5, 10, 10}) || overlapIntersects(Rect{0, 0, 10, 10}, Rect{10, 0, 10, 10}), "intersects must be false for rects that only touch")
}

func TestOverlapOffsetFullScreenWindowsAreSkippedUnlessPlacementCoversScreen(t *testing.T) {
	placed := Rect{0, 0, 500, 400}
	maximized := []overlapWindow{{ID: 2, Frame: Rect{0, 0, 1000, 800}}}
	{
		got := overlapOffsetOf(placed, maximized, 11, 1)
		require.Equalf(t, placed, got, "screen-covering window pushed a normal placement: got %+v", got)
	}
	// A screen-covering placement does consider a screen-covering window underneath it.
	covering := Rect{0, 0, 950, 760}
	got := overlapOffsetOf(covering, maximized, 11, 1)
	{
		want := (Rect{11, 0, 950, 760})
		require.Equalf(t, want, got, "covering placement: got %+v, want %+v", got, want)
	}
}

func TestOverlapOffsetFlipIsItsOwnInverse(t *testing.T) {
	r := Rect{12, 34, 56, 78}
	{
		got := flipOverlapRect(flipOverlapRect(r, 900), 900)
		require.Equalf(t, r, got, "flip twice = %+v, want %+v", got, r)
	}
	{
		got := flipOverlapRect(r, 900)
		require.Equalf(t, Rect{12, 788, 56, 78}, got, "flip = %+v", got)
	}
}

// fakeOverlapNative is the window list and focused identifier of an overlap test.
type fakeOverlapNative struct {
	windows    []stackCycleWindow
	windowsErr error
	id         stackWindowID
	idErr      error
	listCalls  int
}

func (f *fakeOverlapNative) Windows() ([]stackCycleWindow, error) {
	f.listCalls++
	return append([]stackCycleWindow(nil), f.windows...), f.windowsErr
}

func (f *fakeOverlapNative) WindowID(historyWindow) (stackWindowID, error) {
	return f.id, f.idErr
}

// overlapSession returns a session whose focused window is at focus and whose
// display is the 1000 by 800 overlapScreen.
func overlapSession(focus Rect, native overlapWindowNative, on bool) (*actionSession, *fakeWindowState) {
	state := fakeState("focus", focus)
	s := newActionSession(DefaultSettings())
	s.gapSize = 0
	s.cyclingOverlapOffset = on
	s.overlapNative = native
	s.open = func() (historyWindow, error) { return &fakeWindow{state: state, snapshot: state.frame}, nil }
	s.displays = func() ([]Display, int, error) {
		return []Display{{Frame: overlapScreen, Visible: overlapScreen}}, 0, nil
	}
	return s, state
}

func TestOverlapOffsetSessionAppliesToPlacement(t *testing.T) {
	native := &fakeOverlapNative{id: 1, windows: []stackCycleWindow{{ID: 2, Frame: Rect{0, 0, 500, 800}}}}
	s, state := overlapSession(Rect{600, 0, 300, 300}, native, true)
	defer s.Close()
	mustPerform(t, s, "left-half")
	if len(state.applied) != 1 || state.applied[0] != (Rect{11, 0, 500, 800}) {
		require.FailNowf(t, "test failure", "applied %+v, want one frame at X 11", state.applied)
	}
	if native.listCalls != 1 {
		require.FailNowf(t, "test failure", "window list read %d times, want once", native.listCalls)
	}
}

func TestOverlapOffsetSessionOffWhenSettingIsOff(t *testing.T) {
	native := &fakeOverlapNative{id: 1, windows: []stackCycleWindow{{ID: 2, Frame: Rect{0, 0, 500, 800}}}}
	s, state := overlapSession(Rect{600, 0, 300, 300}, native, false)
	defer s.Close()
	mustPerform(t, s, "left-half")
	if len(state.applied) != 1 || state.applied[0] != (Rect{0, 0, 500, 800}) {
		require.FailNowf(t, "test failure", "applied %+v, want the unchanged left half", state.applied)
	}
	require.Equal(t, 0, native.listCalls, "window list read while the setting is off")
}

func TestOverlapOffsetSessionSkipsWithoutWindowListOrIdentifier(t *testing.T) {
	cases := []struct {
		name   string
		native overlapWindowNative
	}{
		{"no window list", nil},
		{"identifier unavailable", &fakeOverlapNative{idErr: errors.New("no id"), windows: []stackCycleWindow{{ID: 2, Frame: Rect{0, 0, 500, 800}}}}},
		{"list unavailable", &fakeOverlapNative{id: 1, windowsErr: errors.New("no list")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, state := overlapSession(Rect{600, 0, 300, 300}, tc.native, true)
			defer s.Close()
			mustPerform(t, s, "left-half")
			if len(state.applied) != 1 || state.applied[0] != (Rect{0, 0, 500, 800}) {
				require.FailNowf(t, "test failure", "applied %+v, want the unchanged left half", state.applied)
			}
		})
	}
}

func TestOverlapOffsetSessionIgnoresFocusedWindow(t *testing.T) {
	// The focused window is the window underneath, so it is not an obstacle to itself.
	native := &fakeOverlapNative{id: 2, windows: []stackCycleWindow{{ID: 2, Frame: Rect{0, 0, 500, 800}}}}
	s, state := overlapSession(Rect{600, 0, 300, 300}, native, true)
	defer s.Close()
	mustPerform(t, s, "left-half")
	if state.applied[0] != (Rect{0, 0, 500, 800}) {
		require.FailNowf(t, "test failure", "applied %+v, want the unchanged left half", state.applied)
	}
}

func TestOverlapOffsetSessionRunsAfterGaps(t *testing.T) {
	// Gaps inset the left half to {10,10,485,780}. A window at the ungapped frame is not
	// an overlap of the gapped placement, so there is no offset. A window at the gapped
	// frame is, and the offset moves the gapped placement.
	gapped := Rect{10, 10, 485, 780}
	for _, tc := range []struct {
		name   string
		window Rect
		want   Rect
	}{
		{"ungapped neighbour", Rect{0, 0, 500, 800}, gapped},
		{"gapped neighbour", gapped, Rect{21, 10, 485, 780}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			native := &fakeOverlapNative{id: 1, windows: []stackCycleWindow{{ID: 2, Frame: tc.window}}}
			s, state := overlapSession(Rect{600, 0, 300, 300}, native, true)
			defer s.Close()
			s.gapSize = 10
			mustPerform(t, s, "left-half")
			if state.applied[0] != tc.want {
				require.FailNowf(t, "test failure", "applied %+v, want %+v", state.applied[0], tc.want)
			}
		})
	}
}

func TestOverlapOffsetSessionSkipsRestore(t *testing.T) {
	native := &fakeOverlapNative{id: 1, windows: []stackCycleWindow{{ID: 2, Frame: Rect{0, 0, 500, 800}}}}
	s, state := overlapSession(Rect{600, 0, 300, 300}, native, true)
	defer s.Close()
	// The restore returns the recorded frame of the window, and no offset is applied to it.
	mustPerform(t, s, "left-half", "restore")
	{
		got := state.applied[len(state.applied)-1]
		require.Equalf(t, Rect{600, 0, 300, 300}, got, "restore applied %+v, want the original frame", got)
	}
}

// upstreamWindowActionNames returns the kebab-case names of the cases that
// upstream WindowAction.positionCycles returns false for, and the active action
// names, both read from the pinned WindowAction.swift.
func upstreamWindowActionNames(t *testing.T) (positionFalse map[string]bool, active []string) {
	t.Helper()
	data, err := os.ReadFile(rectangleUpstreamWindowActionPath)
	if os.IsNotExist(err) {
		t.Skipf("upstream checkout not present at %s", rectangleUpstreamWindowActionPath)
	}
	require.NoError(t, err)
	source := string(data)
	toKebab := func(name string) string {
		var b strings.Builder
		for i, r := range name {
			if i > 0 && r >= 'A' && r <= 'Z' {
				b.WriteByte('-')
			}
			b.WriteRune(r)
		}
		return strings.ToLower(b.String())
	}

	body, ok := strings.CutPrefix(source[strings.Index(source, "var positionCycles: Bool {"):], "var positionCycles: Bool {")
	require.True(t, ok, "positionCycles not found")
	body = body[:strings.Index(body, "default:")]
	positionFalse = map[string]bool{}
	caseName := regexp.MustCompile(`\.([A-Za-z][A-Za-z0-9]*)`)
	for _, line := range strings.Split(body, "\n") {
		if !strings.Contains(line, "case ") && !strings.HasPrefix(strings.TrimSpace(line), ".") {
			continue
		}
		for _, m := range caseName.FindAllStringSubmatch(line, -1) {
			positionFalse[toKebab(m[1])] = true
		}
	}
	require.False(t, !strings.Contains(body, "return false") || len(positionFalse) == 0, "positionCycles false cases not parsed")

	activeBlock := strings.SplitN(source, "static let active = [", 2)
	require.Len(t, activeBlock, 2, "WindowAction.active not found")
	names := strings.SplitN(activeBlock[1], "\n    ]", 2)[0]
	for _, m := range regexp.MustCompile(`\b([A-Za-z][A-Za-z0-9]*)\b`).FindAllStringSubmatch(names, -1) {
		active = append(active, toKebab(m[1]))
	}
	require.Falsef(t, len(active) < 100, "parsed %d active actions", len(active))
	return positionFalse, active
}

func TestOverlapOffsetActionTableMatchesUpstream(t *testing.T) {
	positionFalse, active := upstreamWindowActionNames(t)
	for _, name := range active {
		// Upstream: positionCycles || self == .maximize.
		want := name == "maximize" || !positionFalse[name]
		{
			got := overlapOffsetApplies(name)
			assert.Equalf(t, want, got, "overlapOffsetApplies(%q) = %v, upstream %v", name, got, want)
		}
	}
	assert.False(t, overlapOffsetApplies("restore"), "restore must not offset")
}

func TestOverlapOffsetActionTableSpotChecks(t *testing.T) {
	yes := []string{"left-half", "top-left", "first-third", "center-half", "maximize", "move-left-half", "top-left-sixteenth"}
	no := []string{"almost-maximize", "maximize-height", "larger", "center", "display-two", "move-up", "tile-all", "cascade-all", "restore", "specified"}
	for _, name := range yes {
		assert.Truef(t, overlapOffsetApplies(name), "%s should offset", name)
	}
	for _, name := range no {
		assert.Falsef(t, overlapOffsetApplies(name), "%s should not offset", name)
	}
}

func TestOverlapOffsetSettingDefaultsOff(t *testing.T) {
	require.False(t, DefaultSettings().CyclingOverlapOffset, "cyclingOverlapOffset must default to off")
	s, err := DecodeSettings(strings.NewReader(`{"version":1,"cyclingOverlapOffset":true}`))
	require.NoError(t, err)
	require.True(t, s.CyclingOverlapOffset, "explicit true was not decoded")
	{
		_, ok := reflect.TypeOf(SettingsSnapshot{}).FieldByName("CyclingOverlapOffset")
		require.True(t, ok, "SettingsSnapshot lacks CyclingOverlapOffset")
	}
}
