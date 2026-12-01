package main

import (
	"errors"
	"math"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWindowSizeConstraintExceeded(t *testing.T) {
	req := Rect{0, 0, 600, 800}
	cases := []struct {
		name      string
		requested Rect
		actual    Rect
		resizes   bool
		want      bool
	}{
		{"wider than requested", req, Rect{0, 0, 602, 800}, true, true},
		{"taller than requested", req, Rect{0, 0, 600, 802}, true, true},
		{"exactly requested", req, req, true, false},
		{"one point over is tolerated", req, Rect{0, 0, 601, 801}, true, false},
		{"smaller than requested", req, Rect{0, 0, 300, 400}, true, false},
		{"non-resizing action never", req, Rect{0, 0, 900, 900}, false, false},
		{"zero requested width", Rect{0, 0, 0, 800}, Rect{0, 0, 900, 800}, true, false},
		{"negative actual height", req, Rect{0, 0, 900, -1}, true, false},
		{"NaN actual width", req, Rect{0, 0, math.NaN(), 800}, true, false},
		{"infinite requested width", Rect{0, 0, math.Inf(1), 800}, req, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := windowSizeConstraintExceeded(tc.requested, tc.actual, tc.resizes)
				require.Equalf(t, tc.want, got, "windowSizeConstraintExceeded(%+v, %+v, %v) = %v; want %v", tc.requested, tc.actual, tc.resizes, got, tc.want)
			}
		})
	}
}

// upstreamResizesCases reads the resizes switch of the pinned WindowAction.swift. It
// returns the kebab-case catalogue names that always return false and those that
// return resizeOnDirectionalMove. Every other action returns true.
func upstreamResizesCases(t *testing.T) (alwaysFalse, moveOnly map[string]bool) {
	t.Helper()
	data, err := os.ReadFile(rectangleUpstreamWindowActionPath)
	if err != nil {
		t.Skipf("upstream checkout not present: %v", err)
	}
	block := between(t, string(data), "var resizes: Bool {", "var allowedToExtendOutsideCurrentScreenArea")
	names := regexp.MustCompile(`\.(\w+)`)
	alwaysFalse, moveOnly = map[string]bool{}, map[string]bool{}
	// A case list may span lines; it ends at the colon that precedes its return.
	var pending []string
	inCase := false
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "case "); ok {
			inCase, line = true, rest
		}
		if !inCase {
			continue
		}
		head, tail, found := strings.Cut(line, ":")
		for _, m := range names.FindAllStringSubmatch(head, -1) {
			pending = append(pending, kebabCase(m[1]))
		}
		if !found {
			continue
		}
		result := strings.TrimSpace(tail)
		for _, name := range pending {
			switch {
			case strings.HasPrefix(result, "return false"):
				alwaysFalse[name] = true
			case strings.HasPrefix(result, "return Defaults.resizeOnDirectionalMove"):
				moveOnly[name] = true
			}
		}
		pending, inCase = nil, false
	}
	require.Falsef(t, len(alwaysFalse) == 0 || len(moveOnly) == 0, "parsed %d always-false and %d move cases from upstream resizes", len(alwaysFalse), len(moveOnly))
	return alwaysFalse, moveOnly
}

// TestSizeWarningResizesMatchesUpstream checks every catalogue action against the
// resizes property of the pinned WindowAction.swift. Restore, which the catalogue
// omits, resizes upstream by default.
func TestSizeWarningResizesMatchesUpstream(t *testing.T) {
	alwaysFalse, moveOnly := upstreamResizesCases(t)
	catalogue := map[string]bool{}
	for _, d := range ActionList() {
		catalogue[d.Name] = true
	}
	for _, set := range []map[string]bool{alwaysFalse, moveOnly} {
		for name := range set {
			assert.Truef(t, catalogue[name], "upstream resizes case %q is not in the catalogue", name)
		}
	}
	for _, d := range ActionList() {
		name := d.Name
		if moveOnly[name] {
			assert.Falsef(t, actionResizes(name, false) || !actionResizes(name, true), "%s: resizes should follow resizeOnDirectionalMove", name)
		} else {
			got, want := actionResizes(name, false), !alwaysFalse[name]
			assert.Equalf(t, want, got, "actionResizes(%q, false) = %v; upstream says %v", name, got, want)
		}
		{
			got, want := sizeWarningActionResizes(name, false), actionResizes(name, false)
			assert.Equalf(t, want, got, "sizeWarningActionResizes(%q, false) = %v; want %v", name, got, want)
		}
	}
	assert.Truef(t, sizeWarningActionResizes("restore", false), "restore resizes = false; upstream's default is true")
}

// sizeWarningFake records the notices a session asks for.
type sizeWarningFake struct {
	shows []Rect
	hides int
}

func (f *sizeWarningFake) Show(visible Rect) { f.shows = append(f.shows, visible) }
func (f *sizeWarningFake) Hide()             { f.hides++ }

// twoSizeWarningDisplays has a window on the right display, whose visible frame
// differs from the left one, so the notice's display can be told apart.
var twoSizeWarningDisplays = []Display{
	{Frame: Rect{0, 0, 1200, 800}, Visible: Rect{0, 25, 1200, 775}},
	{Frame: Rect{1200, 0, 1000, 700}, Visible: Rect{1200, 25, 1000, 675}},
}

func sizeWarningSession(b *ffBackend, native *sizeWarningFake, enabled bool) *actionSession {
	s := ffSession(b, false, SubsequentNone)
	s.sizeWarning = native
	s.showSizeWarning = enabled
	return s
}

func TestSizeWarningShownOnRightDisplayWhenConstrainedWriteExceedsRequest(t *testing.T) {
	// The window sits on the right display. left-half asks for 500 by 675 there, and
	// the application keeps 700 by 675.
	w := ffWin("w", Rect{1300, 25, 600, 600})
	w.script = []ffApply{{kind: ffConstrain, frame: Rect{1200, 25, 700, 675}}}
	b := newFFBackend(w)
	b.queue("w")
	native := &sizeWarningFake{}
	s := sizeWarningSession(b, native, true)
	defer s.Close()
	s.displays = func() ([]Display, int, error) { return twoSizeWarningDisplays, 0, nil }
	// Whether the realigned second write succeeds or the constrained error returns,
	// the notice is due, so the error is not checked.
	_ = s.Perform("left-half")
	if !reflect.DeepEqual(native.shows, []Rect{twoSizeWarningDisplays[1].Visible}) {
		require.FailNowf(t, "test failure", "shows = %+v; want the right display's visible frame", native.shows)
	}
	require.GreaterOrEqualf(t, native.hides, 1, "no hide at the start of the action")
}

func TestSizeWarningNotShownWhenSettingOff(t *testing.T) {
	w := ffWin("w", Rect{0, 0, 600, 800})
	w.script = []ffApply{{kind: ffConstrain, frame: Rect{0, 0, 900, 800}}}
	b := newFFBackend(w)
	b.queue("w")
	native := &sizeWarningFake{}
	s := sizeWarningSession(b, native, false)
	defer s.Close()
	_ = s.Perform("left-half")
	if len(native.shows) != 0 {
		require.FailNowf(t, "test failure", "shows = %+v with the setting off", native.shows)
	}
}

func TestSizeWarningNotShownForNonResizingOrWithinTolerance(t *testing.T) {
	// center does not resize, so its constrained write never warns.
	centered := ffWin("c", Rect{0, 0, 600, 800})
	centered.script = []ffApply{{kind: ffConstrain, frame: Rect{0, 0, 900, 800}}}
	// A width one point over the request is tolerated.
	tolerant := ffWin("t", Rect{0, 0, 600, 800})
	tolerant.script = []ffApply{{kind: ffConstrain, frame: Rect{0, 0, 601, 800}}}
	b := newFFBackend(centered, tolerant)
	b.queue("c", "t")
	native := &sizeWarningFake{}
	s := sizeWarningSession(b, native, true)
	defer s.Close()
	_ = s.Perform("center")
	_ = s.Perform("left-half")
	if len(native.shows) != 0 {
		require.FailNowf(t, "test failure", "shows = %+v; want none", native.shows)
	}
}

func TestSizeWarningShownForReadBackFrameOverRequest(t *testing.T) {
	native := &sizeWarningFake{}
	w := &achievedFake{frame: Rect{0, 0, 600, 800}, reached: Rect{0, 0, 760, 800}}
	s := &actionSession{
		open:            func() (historyWindow, error) { return w, nil },
		displays:        func() ([]Display, int, error) { return twoSizeWarningDisplays[:1], 0, nil },
		sizeWarning:     native,
		showSizeWarning: true,
	}
	mustPerform(t, s, "left-half")
	if len(native.shows) != 1 || native.shows[0] != twoSizeWarningDisplays[0].Visible {
		require.FailNowf(t, "test failure", "shows = %+v; want one notice on the display", native.shows)
	}
}

func TestSizeWarningHidesAtStartOfEveryAction(t *testing.T) {
	w := ffWin("w", Rect{0, 0, 600, 800})
	b := newFFBackend(w)
	b.queue("w", "w", "w")
	native := &sizeWarningFake{}
	s := sizeWarningSession(b, native, true)
	defer s.Close()
	_ = s.Perform("left-half")
	_ = s.Perform("right-half")
	_ = s.Perform("restore")
	if native.hides < 3 {
		require.FailNowf(t, "test failure", "hides = %d; want one per action", native.hides)
	}
}

func TestSizeWarningNilNativeIsSafe(t *testing.T) {
	w := ffWin("w", Rect{0, 0, 600, 800})
	w.script = []ffApply{{kind: ffConstrain, frame: Rect{0, 0, 900, 800}}}
	b := newFFBackend(w)
	b.queue("w")
	s := ffSession(b, false, SubsequentNone)
	s.showSizeWarning = true
	defer s.Close()
	_ = s.Perform("left-half")
}

func TestSizeWarningSettingDecoding(t *testing.T) {
	const key = "showMinimumWindowSizeWarning"
	{
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		require.Falsef(t, err != nil || got.ShowMinimumWindowSizeWarning, "omitted %s = %v, err %v; want false", key, got.ShowMinimumWindowSizeWarning, err)
	}
	require.Falsef(t, DefaultSettings().ShowMinimumWindowSizeWarning, "DefaultSettings %s = true; want false", key)
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{`{"version":1,"` + key + `":true}`, true},
		{`{"version":1,"` + key + `":false}`, false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := DecodeSettings(strings.NewReader(tc.input))
			require.Falsef(t, err != nil || got.ShowMinimumWindowSizeWarning != tc.want, "DecodeSettings(%s) = %v, err %v; want %v", tc.input, got.ShowMinimumWindowSizeWarning, err, tc.want)
		})
	}
	{
		_, err := DecodeSettings(strings.NewReader(`{"version":1,"` + key + `":null}`))
		require.Errorf(t, err, "null %s was accepted", key)
	}
}

func TestWriteAchievedFrameReportsReachedFrame(t *testing.T) {
	target := Rect{0, 0, 600, 800}
	ok := &achievedFake{reached: target}
	{
		got, err := writeAchievedFrame(ok, target)
		require.Falsef(t, err != nil || got != target, "read-back success = %+v, %v; want %+v", got, err, target)
	}
	reached := Rect{0, 0, 800, 800}
	constrained := &achievedFake{reached: reached, err: &constrainedPlacementError{Actual: reached, msg: "constrained"}}
	{
		got, err := writeAchievedFrame(constrained, target)
		require.Falsef(t, err == nil || got != reached, "constrained = %+v, %v; want the reached frame and the error", got, err)
	}
	{
		got, err := writeAchievedFrame(&plainFake{}, target)
		require.Falsef(t, err != nil || got != target, "plain success = %+v, %v; want the target", got, err)
	}
	{
		_, err := writeAchievedFrame(&plainFake{err: errors.New("rejected")}, target)
		require.Errorf(t, err, "rejected write returned no error")
	}
	plainConstrained := &plainFake{err: &constrainedPlacementError{Actual: reached, msg: "constrained"}}
	{
		got, err := writeAchievedFrame(plainConstrained, target)
		require.Falsef(t, err == nil || got != reached, "plain constrained = %+v, %v; want the constrained frame", got, err)
	}
}

// achievedFake is a window whose write reads back the frame it reached.
type achievedFake struct {
	frame   Rect
	reached Rect
	err     error
}

func (f *achievedFake) Frame() Rect { return f.frame }
func (f *achievedFake) Apply(r Rect) error {
	_, err := f.ApplyAchieved(r)
	return err
}
func (f *achievedFake) ApplyAchieved(Rect) (Rect, error) {
	f.frame = f.reached
	return f.reached, f.err
}
func (f *achievedFake) Same(other historyWindow) bool { return other == historyWindow(f) }
func (f *achievedFake) Close()                        {}

// plainFake is a window without a read-back.
type plainFake struct {
	err error
}

func (f *plainFake) Frame() Rect                   { return Rect{} }
func (f *plainFake) Apply(Rect) error              { return f.err }
func (f *plainFake) Same(other historyWindow) bool { return other == historyWindow(f) }
func (f *plainFake) Close()                        {}

// TestWindowSizeConstraintExceededForTerminals ports upstream 2.0.5 (228d660):
// a terminal may exceed the request by up to a character cell, and the bundle id
// is read only once the window is larger than requested.
func TestWindowSizeConstraintExceededForTerminals(t *testing.T) {
	requested := Rect{0, 0, 600, 800}
	lookups := 0
	bundle := func(id string) func() (string, bool) {
		return func() (string, bool) { lookups++; return id, true }
	}
	cases := []struct {
		name   string
		actual Rect
		bundle func() (string, bool)
		want   bool
	}{
		{"terminal within a cell", Rect{0, 0, 640, 800}, bundle("com.apple.Terminal"), false},
		{"iterm height within a cell", Rect{0, 0, 600, 839}, bundle("com.googlecode.iterm2"), false},
		{"terminal over a cell", Rect{0, 0, 641, 800}, bundle("com.mitchellh.ghostty"), true},
		{"other app", Rect{0, 0, 602, 800}, bundle("com.example.app"), true},
		{"no bundle lookup", Rect{0, 0, 602, 800}, nil, true},
		{"unavailable bundle", Rect{0, 0, 602, 800}, func() (string, bool) { return "com.apple.Terminal", false }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := windowSizeConstraintExceededForApp(requested, tc.actual, true, tc.bundle)
				assert.Equalf(t, tc.want, got, "%s: got %v, want %v", tc.name, got, tc.want)
			}
		})
	}
	for _, id := range []string{"com.apple.Terminal", "com.googlecode.iterm2", "com.mitchellh.ghostty",
		"net.kovidgoyal.kitty", "org.alacritty", "com.github.wez.wezterm"} {
		assert.Truef(t, sizeWarningCharacterCellBundleIDs[id], "%s missing from the character-cell terminals", id)
	}
	lookups = 0
	require.False(t, windowSizeConstraintExceededForApp(requested, Rect{0, 0, 601, 800}, true, bundle("com.example.app")), "one point over warned")
	require.Equalf(t, 0, lookups, "bundle id read %d times for a window within tolerance; want 0", lookups)
}

type bundledAchievedFake struct {
	*achievedFake
	bundle string
}

func (w bundledAchievedFake) AppBundleID() (string, bool) { return w.bundle, true }

func TestSizeWarningToleratesTerminalCellRounding(t *testing.T) {
	for _, tc := range []struct {
		bundle string
		shows  int
	}{{"com.apple.Terminal", 0}, {"com.example.app", 1}} {
		t.Run(tc.bundle, func(t *testing.T) {
			native := &sizeWarningFake{}
			w := bundledAchievedFake{&achievedFake{frame: Rect{0, 0, 600, 800}, reached: Rect{0, 0, 620, 775}}, tc.bundle}
			s := &actionSession{
				open:            func() (historyWindow, error) { return w, nil },
				displays:        func() ([]Display, int, error) { return twoSizeWarningDisplays[:1], 0, nil },
				sizeWarning:     native,
				showSizeWarning: true,
			}
			mustPerform(t, s, "left-half")
			if len(native.shows) != tc.shows {
				require.FailNowf(t, "test failure", "%s: shows = %+v; want %d", tc.bundle, native.shows, tc.shows)
			}
		})
	}
}
