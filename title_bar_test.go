package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeTitleBarNative struct {
	startErr      error
	running       bool
	starts, stops int
	takes         int
	takesDown     int
	pending       []Point
	pendingDown   []Point
	hit           titleBarHit
	hitErr        error
	hits          int
	hitFunc       func(Point) (titleBarHit, error)
	none          bool
	tabChanges    []time.Time
	settles       int
	resets        int
}

func (f *fakeTitleBarNative) Start() error {
	f.starts++
	if f.startErr != nil {
		return f.startErr
	}
	f.running = true
	return nil
}

func (f *fakeTitleBarNative) Stop() {
	f.stops++
	f.running = false
}

func (f *fakeTitleBarNative) Take() (Point, bool) {
	f.takes++
	if len(f.pending) == 0 {
		return Point{}, false
	}
	p := f.pending[0]
	f.pending = f.pending[1:]
	return p, true
}

func (f *fakeTitleBarNative) TakeMouseDown() (Point, bool) {
	f.takesDown++
	if len(f.pendingDown) == 0 {
		return Point{}, false
	}
	p := f.pendingDown[0]
	f.pendingDown = f.pendingDown[1:]
	return p, true
}

func (f *fakeTitleBarNative) TakeTabButtonChange() (time.Time, bool) {
	if len(f.tabChanges) == 0 {
		return time.Time{}, false
	}
	at := f.tabChanges[0]
	f.tabChanges = f.tabChanges[1:]
	return at, true
}

func (f *fakeTitleBarNative) TakeSequenceReset() bool {
	if f.resets == 0 {
		return false
	}
	f.resets--
	return true
}

func (f *fakeTitleBarNative) SettleClick() { f.settles++ }

func (f *fakeTitleBarNative) Hit(p Point) (titleBarHit, error) {
	f.hits++
	if f.hitFunc != nil {
		return f.hitFunc(p)
	}
	return f.hit, f.hitErr
}

func (f *fakeTitleBarNative) SystemDoubleClickActionNone() bool { return f.none }

// titleBarWindowHit is a hit on a window's title bar at y 0 to 28 in a window
// of an application whose bundle identifier is available.
func titleBarWindowHit(w historyWindow) titleBarHit {
	return titleBarHit{
		Window:            w,
		TitleBar:          Rect{0, 0, 100, 28},
		HasTitleBar:       true,
		IsWindow:          true,
		BundleID:          "com.example.app",
		BundleIDAvailable: true,
	}
}

func TestUpstreamWindowActionTableCoversEnum(t *testing.T) {
	{
		got := len(upstreamWindowActions)
		require.Equalf(t, 143, got, "table has %d upstream cases; want 143", got)
	}
	seenRaw := map[int]bool{}
	cli := map[string]bool{}
	for _, a := range upstreamWindowActions {
		assert.Falsef(t, seenRaw[a.Raw], "raw value %d appears twice", a.Raw)
		seenRaw[a.Raw] = true
		if a.CLI == "" {
			continue
		}
		{
			got := rectangleActionName(a.Upstream)
			assert.Equalf(t, a.CLI, got, "%s maps to %q, want %q", a.Upstream, a.CLI, got)
		}
		cli[a.CLI] = true
	}
	want := map[string]bool{"restore": true}
	for _, d := range ActionList() {
		want[d.Name] = true
	}
	assert.Lenf(t, cli, len(want), "table has %d CLI names; catalogue plus restore has %d", len(cli), len(want))
	for name := range want {
		assert.Truef(t, cli[name], "CLI action %q has no upstream case", name)
	}
}

func TestUpstreamWindowActionSpotChecks(t *testing.T) {
	cases := []struct {
		raw  int
		name string
	}{
		{0, "left-half"},
		{2, "maximize"},
		{19, "restore"},
	}
	for _, c := range cases {
		{
			got, ok := titleBarActionName(c.raw)
			assert.Falsef(t, !ok || got != c.name, "raw %d = %q, %v; want %q", c.raw, got, ok, c.name)
		}
		{
			raw, ok := titleBarRawForAction(c.name)
			assert.Falsef(t, !ok || raw != c.raw, "action %q = %d, %v; want %d", c.name, raw, ok, c.raw)
		}
	}
	for raw, name := range map[int]string{68: "left-todo", 69: "right-todo"} {
		{
			got, ok := titleBarActionName(raw)
			assert.Falsef(t, !ok || got != name, "raw %d = %q, %v; want %q", raw, got, ok, name)
		}
	}
	{
		_, ok := titleBarActionName(7)
		assert.False(t, ok, "raw 7 is not an upstream case but was mapped")
	}
}

func TestTitleBarClickAccepted(t *testing.T) {
	base := titleBarSettingsFrom(DefaultSettings())
	inside := Point{50, 10}
	below := Point{50, 40}
	toolbarPoint := Point{50, 50}
	withToolbar := func(h titleBarHit) titleBarHit {
		h.Toolbar = Rect{0, 28, 100, 40}
		h.HasToolbar = true
		return h
	}
	withFlag := func(set func(*titleBarHit)) titleBarHit {
		h := titleBarWindowHit(nil)
		h.IsWindow = false
		set(&h)
		return h
	}
	cases := []struct {
		name     string
		hit      titleBarHit
		at       Point
		settings titleBarSettings
		want     bool
	}{
		{"window inside the title bar", titleBarWindowHit(nil), inside, base, true},
		{"below the title bar", titleBarWindowHit(nil), below, base, false},
		{"no title bar frame", func() titleBarHit { h := titleBarWindowHit(nil); h.HasTitleBar = false; return h }(), inside, base, false},
		{"toolbar joins the title bar", withToolbar(titleBarWindowHit(nil)), toolbarPoint, base, true},
		{"toolbar ignored by bundle", withToolbar(titleBarWindowHit(nil)), toolbarPoint, titleBarSettings{Restore: true, ToolbarIgnoredApps: []string{"com.example.app"}}, false},
		{"default toolbar ignore list", withToolbar(func() titleBarHit { h := titleBarWindowHit(nil); h.BundleID = "epp.package.java"; return h }()), toolbarPoint, titleBarSettingsFrom(DefaultSettings()), false},
		{"toolbar counted when bundle unavailable", func() titleBarHit { h := withToolbar(titleBarWindowHit(nil)); h.BundleIDAvailable = false; return h }(), toolbarPoint, base, true},
		{"toolbar element", withFlag(func(h *titleBarHit) { h.IsToolbar = true }), inside, base, true},
		{"group element", withFlag(func(h *titleBarHit) { h.IsGroup = true }), inside, base, true},
		{"tab group element", withFlag(func(h *titleBarHit) { h.IsTabGroup = true }), inside, base, true},
		{"static text inside a tab", withFlag(func(h *titleBarHit) { h.IsStaticText = true; h.IsTabButton = true }), inside, base, false},
		{"group inside a tab", withFlag(func(h *titleBarHit) { h.IsGroup = true; h.IsTabButton = true }), inside, base, false},
		{"static text element", withFlag(func(h *titleBarHit) { h.IsStaticText = true }), inside, base, true},
		{"title bar spacer", withFlag(func(h *titleBarHit) { h.IsTitleBarSpacer = true }), inside, base, true},
		{"other element refused", withFlag(func(h *titleBarHit) {}), inside, base, false},
		{"disabled app refused", titleBarWindowHit(nil), inside, titleBarSettings{Restore: true, DisabledApps: []string{"com.example.app"}}, false},
		{"ignored app refused", titleBarWindowHit(nil), inside, titleBarSettings{Restore: true, IgnoredApps: []string{"com.example.app"}}, false},
		{"other app allowed by lists", titleBarWindowHit(nil), inside, titleBarSettings{Restore: true, DisabledApps: []string{"com.other"}, IgnoredApps: []string{"com.other"}}, true},
		{"lists fail closed without bundle id", func() titleBarHit { h := titleBarWindowHit(nil); h.BundleIDAvailable = false; return h }(), inside, titleBarSettings{IgnoredApps: []string{"com.example.app"}}, false},
		{"no lists accept without bundle id", func() titleBarHit { h := titleBarWindowHit(nil); h.BundleIDAvailable = false; return h }(), inside, base, true},
	}
	for _, c := range cases {
		{
			got := titleBarClickAccepted(c.hit, c.at, c.settings)
			assert.Equalf(t, c.want, got, "%s: accepted = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestResolveTitleBarActionRestoresRepeatedAction(t *testing.T) {
	st := fakeState("a", Rect{10, 10, 20, 20})
	backend := windowBackend(st, 1, nil)
	s := newFakeSession(backend, false)
	defer s.Close()
	mustPerform(t, s, "maximize")
	maximized := st.frame
	cases := []struct {
		name    string
		frame   Rect
		action  string
		enabled bool
		want    string
	}{
		{"repeat restores", maximized, "maximize", true, "restore"},
		{"restore disabled", maximized, "maximize", false, "maximize"},
		{"moved since last action", Rect{0, 0, 50, 50}, "maximize", true, "maximize"},
		{"different action", maximized, "left-half", true, "left-half"},
		{"explicit restore unchanged", maximized, "restore", true, "restore"},
	}
	for _, c := range cases {
		w := &fakeWindow{state: st, snapshot: c.frame}
		{
			got := s.resolveTitleBarAction(w, c.action, c.enabled)
			assert.Equalf(t, c.want, got, "%s: resolved %q, want %q", c.name, got, c.want)
		}
	}
	other := fakeState("b", maximized)
	{
		got := s.resolveTitleBarAction(&fakeWindow{state: other, snapshot: maximized}, "maximize", true)
		assert.Equalf(t, string("maximize"), got, "untracked window resolved %q, want maximize", got)
	}
}

// titleBarFixture wires a controller to a fake native source, a fake window
// backend and a session with the given settings.
type titleBarFixture struct {
	native  *fakeTitleBarNative
	backend *fakeHistoryBackend
	session *actionSession
	ctrl    *titleBarController
	logs    []string
	state   *fakeWindowState
	clock   *fakeTitleClock
}

// fakeTitleClock is the controller's clock, advanced by the tests.
type fakeTitleClock struct{ now time.Time }

func (c *fakeTitleClock) Now() time.Time { return c.now }

func newTitleBarFixture(t *testing.T, s SettingsSnapshot) *titleBarFixture {
	t.Helper()
	st := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": st, "b": fakeState("b", Rect{30, 30, 10, 10})}}
	session := newFakeSession(backend, false)
	t.Cleanup(session.Close)
	f := &titleBarFixture{native: &fakeTitleBarNative{none: true}, backend: backend, session: session, state: st}
	f.native.hit = titleBarWindowHit(&fakeWindow{state: st, snapshot: st.frame})
	f.clock = &fakeTitleClock{now: time.Unix(1_700_000_000, 0)}
	f.ctrl = &titleBarController{native: f.native, session: session, now: f.clock.Now, logf: func(format string, args ...any) {
		f.logs = append(f.logs, format)
	}}
	noErr(t, f.ctrl.Sync(s))
	return f
}

func titleBarSettingsOn(action string) SettingsSnapshot {
	s := DefaultSettings()
	s.DoubleClickTitleBar = action
	return s
}

// click takes a double click and lets its settle time pass, so the action runs
// unless a tab-button change vetoes it.
func (f *titleBarFixture) click(t *testing.T) {
	t.Helper()
	f.native.pending = append(f.native.pending, Point{50, 10})
	f.ctrl.Poll()
	f.settle()
}

// settle advances past the settle time and polls, which decides a taken double click.
func (f *titleBarFixture) settle() {
	f.clock.now = f.clock.now.Add(titleBarSettle)
	f.ctrl.Poll()
}

func TestTitleBarNativeNotStartedWhenActionOff(t *testing.T) {
	native := &fakeTitleBarNative{}
	c := &titleBarController{native: native}
	noErr(t, c.Sync(DefaultSettings()))
	if native.starts != 0 || native.running {
		assert.Failf(t, "test failure", "tap started %d times while the action is off", native.starts)
	}
	c.Poll()
	assert.Equal(t, 0, native.takes, "Poll consulted the tap while it was not installed")
}

func TestTitleBarSyncStartsAndStopsOnReload(t *testing.T) {
	native := &fakeTitleBarNative{}
	c := &titleBarController{native: native}
	noErr(t, c.Sync(titleBarSettingsOn("maximize")))
	noErr(t, c.Sync(titleBarSettingsOn("left-half")))
	if native.starts != 1 || !native.running {
		require.FailNowf(t, "test failure", "starts = %d, running = %v; want one start that stays running", native.starts, native.running)
	}
	noErr(t, c.Sync(DefaultSettings()))
	if native.stops != 1 || native.running {
		require.FailNowf(t, "test failure", "stops = %d, running = %v; want the reload to stop the tap", native.stops, native.running)
	}
	noErr(t, c.Sync(titleBarSettingsOn("maximize")))
	if native.starts != 2 || !native.running {
		require.FailNowf(t, "test failure", "starts = %d; want a second start after re-enabling", native.starts)
	}
	c.Stop()
	c.Stop()
	if native.stops != 2 {
		assert.Failf(t, "test failure", "stops = %d after Stop twice; want 2", native.stops)
	}
}

func TestTitleBarSyncReportsStartFailure(t *testing.T) {
	native := &fakeTitleBarNative{startErr: errors.New("no event tap")}
	c := &titleBarController{native: native}
	{
		err := c.Sync(titleBarSettingsOn("maximize"))
		require.Error(t, err, "start failure was not reported")
	}
	c.Poll()
	assert.Equal(t, 0, native.takes, "Poll ran after a failed start")
}

func TestTitleBarClickIgnoredWhenSystemSettingIsNotNone(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.native.none = false
	f.click(t)
	if f.native.hits != 0 || f.backend.displayCalls != 0 || len(f.state.applied) != 0 {
		assert.Failf(t, "test failure", "click acted with the system setting not None: hits=%d applied=%v", f.native.hits, f.state.applied)
	}
}

func TestTitleBarClickSkippedWhenWindowNotFocused(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	other := fakeState("b", Rect{30, 30, 10, 10})
	f.native.hit = titleBarWindowHit(&fakeWindow{state: other, snapshot: other.frame})
	f.backend.next = []string{"a"}
	f.click(t)
	assert.Falsef(t, len(f.state.applied) != 0 || len(other.applied) != 0, "a window was moved although the clicked window was not focused")
	if f.state.closed == 0 || len(f.logs) == 0 {
		assert.Failf(t, "test failure", "focused window not closed or skip not logged: closed=%d logs=%v", f.state.closed, f.logs)
	}
}

func TestTitleBarClickIgnoredForIgnoredApp(t *testing.T) {
	s := titleBarSettingsOn("maximize")
	s.DoubleClickTitleBarIgnoredApps = []string{"com.example.app"}
	f := newTitleBarFixture(t, s)
	f.backend.next = []string{"a"}
	f.click(t)
	if len(f.state.applied) != 0 {
		assert.Failf(t, "test failure", "ignored application was moved: %v", f.state.applied)
	}
}

func TestTitleBarClickNoHitIsSilent(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.native.hitErr = errors.New("no window under the click")
	f.click(t)
	if len(f.state.applied) != 0 || len(f.logs) != 0 {
		assert.Failf(t, "test failure", "unresolved click acted or logged: applied=%v logs=%v", f.state.applied, f.logs)
	}
}

func TestTitleBarDoubleClickMaximizesThenRestores(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.click(t)
	wantFrame(t, f.state, Rect{0, 0, 100, 100}, "first double click left")
	history := f.session.states
	require.Falsef(t, len(history) != 1 || history[0].lastAction != "maximize", "history not recorded: %+v", history)

	f.backend.next = []string{"a"}
	f.native.hit = titleBarWindowHit(&fakeWindow{state: f.state, snapshot: f.state.frame})
	f.click(t)
	wantFrame(t, f.state, Rect{10, 10, 20, 20}, "second double click left")
}

func TestTitleBarDoubleClickWithRestoreDisabledMaximizesAgain(t *testing.T) {
	s := titleBarSettingsOn("maximize")
	s.DoubleClickTitleBarRestore = false
	f := newTitleBarFixture(t, s)
	f.backend.next = []string{"a"}
	f.click(t)
	f.backend.next = []string{"a"}
	f.native.hit = titleBarWindowHit(&fakeWindow{state: f.state, snapshot: f.state.frame})
	f.click(t)
	wantFrame(t, f.state, Rect{0, 0, 100, 100}, "second double click with restore off left")
}

func TestRunListenerWithPollCallsPollPerIteration(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	source := &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left-half"}, {Key: "B", Action: "right-half"}}}
	polls := 0
	actions := 0
	err := runListenerWithPoll(ctx, source, func(Shortcut) error { actions++; return nil }, func(error) {}, func() error { polls++; return nil })
	require.Falsef(t, err == nil || err.Error() != "test end", "runListenerWithPoll error = %v; want the source's end", err)
	assert.Falsef(t, polls != 2 || actions != 2, "polls = %d, actions = %d; want 2 each", polls, actions)
}

func decodeTitleBarSettings(t *testing.T, doc string) (SettingsSnapshot, error) {
	t.Helper()
	return DecodeSettings(strings.NewReader(doc))
}

func TestDoubleClickTitleBarDefaults(t *testing.T) {
	s, err := decodeTitleBarSettings(t, `{"version":1}`)
	require.NoError(t, err)
	assert.Falsef(t, s.DoubleClickTitleBar != "" || !s.DoubleClickTitleBarRestore, "defaults: action %q, restore %v", s.DoubleClickTitleBar, s.DoubleClickTitleBarRestore)
	assert.Lenf(t, s.DoubleClickTitleBarIgnoredApps, 0, "title bar ignored apps default = %v; want none", s.DoubleClickTitleBarIgnoredApps)
	assert.Falsef(t, len(s.DoubleClickToolBarIgnoredApps) != 1 || s.DoubleClickToolBarIgnoredApps[0] != "epp.package.java", "toolbar ignored apps default = %v", s.DoubleClickToolBarIgnoredApps)
}

func TestDoubleClickTitleBarDecodeAndRoundTrip(t *testing.T) {
	s, err := decodeTitleBarSettings(t, `{"version":1,"doubleClickTitleBar":"restore","doubleClickTitleBarRestore":false,"doubleClickTitleBarIgnoredApps":["com.example.a"],"doubleClickToolBarIgnoredApps":[]}`)
	require.NoError(t, err)
	require.Falsef(t, s.DoubleClickTitleBar != "restore" || s.DoubleClickTitleBarRestore || len(s.DoubleClickTitleBarIgnoredApps) != 1 || len(s.DoubleClickToolBarIgnoredApps) != 0, "decoded %+v", s)
	data, err := EncodeSettings(s)
	require.NoError(t, err)
	again, err := DecodeSettings(bytes.NewReader(data))
	require.NoError(t, err)
	assert.Falsef(t, again.DoubleClickTitleBar != "restore" || again.DoubleClickTitleBarRestore || again.DoubleClickTitleBarIgnoredApps[0] != "com.example.a" || len(again.DoubleClickToolBarIgnoredApps) != 0, "round trip changed settings: %+v", again)
	var keys map[string]json.RawMessage
	noErr(t, json.Unmarshal(data, &keys))
	if string(keys["doubleClickToolBarIgnoredApps"]) != "[]" {
		assert.Failf(t, "test failure", "explicit empty toolbar list encoded as %s", keys["doubleClickToolBarIgnoredApps"])
	}
}

func TestDoubleClickTitleBarRejections(t *testing.T) {
	cases := map[string]string{
		"unknown action":       `{"version":1,"doubleClickTitleBar":"no-such-action"}`,
		"null action":          `{"version":1,"doubleClickTitleBar":null}`,
		"null restore":         `{"version":1,"doubleClickTitleBarRestore":null}`,
		"non-bool restore":     `{"version":1,"doubleClickTitleBarRestore":"yes"}`,
		"null title bar apps":  `{"version":1,"doubleClickTitleBarIgnoredApps":null}`,
		"null toolbar apps":    `{"version":1,"doubleClickToolBarIgnoredApps":null}`,
		"duplicate toolbar":    `{"version":1,"doubleClickToolBarIgnoredApps":["a","a"]}`,
		"whitespace title app": `{"version":1,"doubleClickTitleBarIgnoredApps":[" a"]}`,
		"legacy document":      `{"shortcuts":[],"doubleClickTitleBar":"maximize"}`,
	}
	for name, doc := range cases {
		{
			_, err := DecodeSettings(strings.NewReader(doc))
			assert.Errorf(t, err, "%s: decode succeeded", name)
		}
	}
	{
		_, err := DecodeSettings(strings.NewReader(`{"version":1,"doubleClickTitleBar":"no-such-action"}`))
		assert.Falsef(t, err == nil || !strings.Contains(err.Error(), "doubleClickTitleBar"), "unknown action error does not name the key: %v", err)
	}
	ok, err := decodeTitleBarSettings(t, `{"version":1,"doubleClickTitleBar":"restore"}`)
	assert.Falsef(t, err != nil || ok.DoubleClickTitleBar != "restore", "restore not accepted: %v", err)
	s := DefaultSettings()
	s.DoubleClickTitleBar = "no-such-action"
	{
		_, err := EncodeSettings(s)
		assert.Error(t, err, "EncodeSettings accepted an unknown action")
	}
}

func TestDoubleClickTitleBarRectangleImportExport(t *testing.T) {
	doc := `{"bundleId":"com.knollsoft.Rectangle","version":"0","shortcuts":{},"defaults":{
		"doubleClickTitleBar":{"int":3},
		"doubleClickTitleBarRestore":{"int":2},
		"doubleClickTitleBarIgnoredApps":{"string":"[\"com.example.app\"]"},
		"doubleClickToolBarIgnoredApps":{"string":"[]"}}}`
	settings, notes, err := ImportRectangleConfig(strings.NewReader(doc))
	require.NoError(t, err)
	assert.Falsef(t, settings.DoubleClickTitleBar != "maximize" || settings.DoubleClickTitleBarRestore || len(settings.DoubleClickToolBarIgnoredApps) != 0, "imported %+v", settings)
	assert.Falsef(t, len(settings.DoubleClickTitleBarIgnoredApps) != 1 || settings.DoubleClickTitleBarIgnoredApps[0] != "com.example.app", "imported ignored apps %v", settings.DoubleClickTitleBarIgnoredApps)
	assert.Truef(t, hasImportNote(notes, importNoteImported, "defaults.doubleClickTitleBar"), "no imported note for the title bar action: %+v", notes)

	unmappable := strings.Replace(doc, `"int":3`, `"int":7`, 1)
	settings, notes, err = ImportRectangleConfig(strings.NewReader(unmappable))
	require.NoError(t, err)
	assert.Falsef(t, settings.DoubleClickTitleBar != "" || !hasImportNote(notes, importNoteSkipped, "defaults.doubleClickTitleBar"), "unmappable value not reported: action %q, notes %+v", settings.DoubleClickTitleBar, notes)

	restoreDoc := strings.Replace(doc, `"int":3`, `"int":20`, 1)
	settings, _, err = ImportRectangleConfig(strings.NewReader(restoreDoc))
	assert.Falsef(t, err != nil || settings.DoubleClickTitleBar != "restore", "restore value imported as %q (%v)", settings.DoubleClickTitleBar, err)

	source := DefaultSettings()
	source.DoubleClickTitleBar = "left-half"
	source.DoubleClickTitleBarRestore = false
	source.DoubleClickTitleBarIgnoredApps = []string{"com.example.b"}
	data, _, err := ExportRectangleConfig(source)
	require.NoError(t, err)
	assert.Falsef(t, !bytes.Contains(data, []byte(`"doubleClickTitleBar": {`)) || !bytes.Contains(data, []byte(`"int": 1`)), "left-half exported without Rectangle value 1 (leftHalf 0 plus one): %s", data)
	back, _, err := ImportRectangleConfig(bytes.NewReader(data))
	require.NoError(t, err)
	assert.Falsef(t, back.DoubleClickTitleBar != "left-half" || back.DoubleClickTitleBarRestore || len(back.DoubleClickTitleBarIgnoredApps) != 1, "export round trip changed settings: %+v", back)
}

func hasImportNote(notes []ImportNote, kind, key string) bool {
	for _, n := range notes {
		if n.Kind == kind && n.Key == key {
			return true
		}
	}
	return false
}

func TestTitleBarTabButtonPressSequenceVetoesDoubleClick(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.pendingDown = []Point{{10, 10}}
	f.native.pending = []Point{{10, 10}}
	f.native.hitFunc = func(p Point) (titleBarHit, error) {
		hit := titleBarWindowHit(&fakeWindow{state: f.state, snapshot: f.state.frame})
		if f.native.takes == 0 {
			hit.IsTabButton = true
		} else {
			hit.IsTabButton = false
		}
		return hit, nil
	}
	f.ctrl.Poll()
	f.settle()
	if len(f.state.applied) != 0 {
		assert.Failf(t, "test failure", "double-click action ran (%v); want 0 due to tab button mouse-down sequence veto", f.state.applied)
	}
}

func TestTitleBarNormalPressDoesNotVetoDoubleClick(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.pendingDown = []Point{{50, 10}}
	f.native.pending = []Point{{50, 10}}
	f.native.hitFunc = func(p Point) (titleBarHit, error) {
		hit := titleBarWindowHit(&fakeWindow{state: f.state, snapshot: f.state.frame})
		hit.IsTabButton = false
		return hit, nil
	}
	f.ctrl.Poll()
	f.settle()
	if len(f.state.applied) != 1 {
		assert.Failf(t, "test failure", "double-click action applied %d times; want 1", len(f.state.applied))
	}
}

func TestTitleBarTabChangeBeforeDoubleClickVetoes(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.tabChanges = []time.Time{f.clock.now}
	f.ctrl.Poll()
	f.native.pending = []Point{{50, 10}}
	f.ctrl.Poll()
	f.settle()
	if len(f.state.applied) != 0 {
		assert.Failf(t, "test failure", "double-click action ran (%v); want a veto from the tab-button change", f.state.applied)
	}
}

func TestTitleBarTabChangeAfterDoubleClickWithinSettleVetoes(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.pending = []Point{{50, 10}}
	f.ctrl.Poll()
	f.clock.now = f.clock.now.Add(10 * time.Millisecond)
	f.native.tabChanges = []time.Time{f.clock.now}
	f.ctrl.Poll()
	if len(f.state.applied) != 0 {
		require.FailNowf(t, "test failure", "double click decided before its settle time: %v", f.state.applied)
	}
	f.clock.now = f.clock.now.Add(20 * time.Millisecond)
	f.ctrl.Poll()
	if len(f.state.applied) != 0 {
		assert.Failf(t, "test failure", "double-click action ran (%v); want a veto from a change within the settle time", f.state.applied)
	}
}

func TestTitleBarDoubleClickWaitsForSettleWithoutTabChange(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.pending = []Point{{50, 10}}
	f.ctrl.Poll()
	f.clock.now = f.clock.now.Add(titleBarSettle - time.Millisecond)
	f.ctrl.Poll()
	if len(f.state.applied) != 0 {
		require.FailNowf(t, "test failure", "double click ran %v before the settle time", f.state.applied)
	}
	f.clock.now = f.clock.now.Add(time.Millisecond)
	f.ctrl.Poll()
	if len(f.state.applied) != 1 {
		assert.Failf(t, "test failure", "double-click action applied %d times after the settle time; want 1", len(f.state.applied))
	}
	if f.native.settles != 1 {
		assert.Failf(t, "test failure", "click sequence settled %d times; want 1", f.native.settles)
	}
}

func TestTitleBarStaleTabChangeDoesNotVeto(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.tabChanges = []time.Time{f.clock.now.Add(-700 * time.Millisecond)}
	f.native.pending = []Point{{50, 10}}
	f.ctrl.Poll()
	f.settle()
	if len(f.state.applied) != 1 {
		assert.Failf(t, "test failure", "double-click action applied %d times after a stale change; want 1", len(f.state.applied))
	}
}

func TestTitleBarTabChangeAgingPastWindowDuringSettleDoesNotVeto(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.tabChanges = []time.Time{f.clock.now.Add(-(titleBarTabButtonWindow - 10*time.Millisecond))}
	f.native.pending = []Point{{50, 10}}
	f.ctrl.Poll()
	f.settle()
	if len(f.state.applied) != 1 {
		assert.Failf(t, "test failure", "double-click action applied %d times; want 1 once the change is older than the window", len(f.state.applied))
	}
}

func TestTitleBarStopClearsPendingDoubleClick(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.pending = []Point{{50, 10}}
	f.ctrl.Poll()
	f.ctrl.Stop()
	noErr(t, f.ctrl.Sync(titleBarSettingsOn("maximize")))
	f.settle()
	if len(f.state.applied) != 0 {
		assert.Failf(t, "test failure", "double-click action ran (%v) after Stop; want the pending click dropped", f.state.applied)
	}
	{
		_, ok := f.ctrl.NextDeadline()
		assert.False(t, ok, "NextDeadline reports a pending click after Stop")
	}
}

func TestTitleBarSequenceResetForgetsTabButtonPress(t *testing.T) {
	f := newTitleBarFixture(t, titleBarSettingsOn("maximize"))
	f.backend.next = []string{"a"}
	f.native.pendingDown = []Point{{10, 10}}
	f.native.hitFunc = func(p Point) (titleBarHit, error) {
		hit := titleBarWindowHit(&fakeWindow{state: f.state, snapshot: f.state.frame})
		hit.IsTabButton = p.X == 10 && f.native.takesDown == 1 && f.native.hits == 1
		return hit, nil
	}
	f.ctrl.Poll() // the press lands on a tab button
	require.True(t, f.ctrl.tabButtonHit, "tab-button press was not recorded")
	// A key press between the clicks ends the sequence, as upstream's does.
	f.native.resets = 1
	f.native.pending = []Point{{50, 10}}
	f.ctrl.Poll()
	f.settle()
	if len(f.state.applied) != 1 {
		assert.Failf(t, "test failure", "double-click action applied %d times; want 1 after the sequence reset", len(f.state.applied))
	}
}
