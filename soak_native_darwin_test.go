//go:build darwin && cgo

package main

import (
	"encoding/json"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/stackbadge"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNativeSoak repeats the native paths that need no other application's window,
// several hundred times each, so that a leak in the native_*darwin.m files shows up under the
// macOS leaks tool and as unbounded memory growth: the status menu's construction and
// the presentation applied when it opens, the settings window's Show, Update, Take and
// Close, the footprint, size notice and stack badge panels, text conversions with
// valid and invalid UTF-8, display enumeration, CGWindowList reads (read-only) and
// Accessibility reads of this process only. The status item is this process's own,
// the settings window is ordered behind the other windows without activating the
// process, and the panels are non-activating; the frontmost process is read before
// and after every path, and a change fails the path. Nothing is written to another
// process and no input is synthesized. The windows flash on screen while the soak
// runs, so it runs only with GOWINDOWMANAGER_NATIVE_SOAK=1. GOWINDOWMANAGER_NATIVE_SOAK_ITERATIONS
// sets the iterations of each path in each round (300 by default),
// GOWINDOWMANAGER_NATIVE_SOAK_PATHS a comma-separated subset of the paths, and
// GOWINDOWMANAGER_NATIVE_SOAK_HOLD a duration to wait at the end for heap or vmmap. The procedure for
// running it under leaks is in docs/native-validation.md.
func TestNativeSoak(t *testing.T) {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_SOAK") != "1" {
		t.Skip("set GOWINDOWMANAGER_NATIVE_SOAK=1 to repeat the native paths")
	}
	require.True(t, (len(soakResults)) != (0), "the soak did not run on the main thread")
	for _, c := range soakResults {
		t.Run(c.name, func(t *testing.T) {
			for _, line := range c.rec.logs {
				t.Log(line)
			}
			for _, failure := range c.rec.fails {
				assert.Fail(t, failure)
			}
		})
	}
}

var soakResults []panelCaseResult

// AppKit must run on the main thread, which TestMain owns, so the soak runs there.
func init() {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_SOAK") == "1" {
		mainThreadChecks = append(mainThreadChecks, runNativeSoak)
	}
}

const (
	soakRounds = 4
	// soakGrowthLimit is the most the physical footprint may grow between the end of
	// the first round, by which time AppKit's caches are warm, and the end of the last.
	soakGrowthLimit = 8 << 20
)

type soakPath struct {
	name string
	run  func(r *recorder, i int)
}

func runNativeSoak() {
	iterations := 300
	if v, err := strconv.Atoi(os.Getenv("GOWINDOWMANAGER_NATIVE_SOAK_ITERATIONS")); err == nil && v > 0 {
		iterations = v
	}
	setup := &recorder{}
	soakResults = append(soakResults, panelCaseResult{"Setup", setup})
	screens, _, err := displays()
	if err != nil || len(screens) == 0 {
		setup.Errorf("no displays: %v", err)
		return
	}
	visible := screens[0].Visible
	settingsWindowSetQuiet(true)
	defer settingsWindowSetQuiet(false)
	menu := darwinMenuBar{}
	if err := menu.Start(); err != nil {
		setup.Errorf("status item: %v", err)
		return
	}
	defer menu.Stop()

	paths := []soakPath{
		{"StatusMenu", soakStatusMenu},
		{"StatusItemRestart", soakStatusRestart},
		{"SettingsWindow", soakSettingsWindow()},
		{"Footprint", func(r *recorder, i int) { soakFootprint(r, i, visible) }},
		{"SizeWarning", func(r *recorder, i int) { soakSizeWarning(i, visible) }},
		{"StackBadge", func(r *recorder, i int) { soakStackBadge(r, i, visible) }},
		{"Text", soakText},
		{"Displays", soakDisplays},
		{"WindowList", soakWindowList},
		{"OwnAccessibility", func(r *recorder, i int) { soakOwnAccessibility(r, i, visible) }},
	}
	if only := os.Getenv("GOWINDOWMANAGER_NATIVE_SOAK_PATHS"); only != "" {
		names := strings.Split(only, ",")
		paths = slices.DeleteFunc(paths, func(p soakPath) bool { return !slices.Contains(names, p.name) })
	}
	results := make([]*recorder, len(paths))
	for i, p := range paths {
		results[i] = &recorder{}
		soakResults = append(soakResults, panelCaseResult{p.name, results[i]})
	}
	memory := &recorder{}
	soakResults = append(soakResults, panelCaseResult{"Memory", memory})

	before, beforeOK := darwinCursorSource{}.FrontmostPID()
	setup.Logf("%d rounds of %d iterations per path; frontmost pid before %d (ours %d)", soakRounds, iterations, before, os.Getpid())
	if !beforeOK || before == os.Getpid() {
		setup.Errorf("frontmost pid before the soak is %d (ok %v); this process must not be frontmost", before, beforeOK)
	}
	var footprints []uint64
	for round := range soakRounds {
		start := time.Now()
		for pi, p := range paths {
			r := results[pi]
			pathStart := time.Now()
			startResident, startFootprint, _ := processMemory()
			for i := range iterations {
				p.run(r, round*iterations+i)
				if i%25 == 0 {
					spinMainRunLoop(time.Millisecond)
				}
			}
			soakSettle()
			endResident, endFootprint, _ := processMemory()
			r.Logf("round %d: %v; resident %s -> %s, footprint %s -> %s", round+1, time.Since(pathStart).Round(time.Millisecond),
				soakMB(startResident), soakMB(endResident), soakMB(startFootprint), soakMB(endFootprint))
			soakCheckFocus(r, fmt.Sprintf("round %d", round+1), before)
			if own := ownOnscreenWindows(); len(own) != 0 {
				r.Errorf("round %d: this process still has on-screen windows after the path: %+v", round+1, own)
			}
		}
		resident, footprint, ok := processMemory()
		if !ok {
			memory.Error("task_info failed")
			return
		}
		footprints = append(footprints, footprint)
		memory.Logf("after round %d (%v): resident %s, footprint %s", round+1, time.Since(start).Round(time.Millisecond), soakMB(resident), soakMB(footprint))
	}
	if growth := int64(footprints[len(footprints)-1]) - int64(footprints[0]); growth > soakGrowthLimit {
		memory.Errorf("footprint grew %s from the end of round 1 to the end of round %d; want at most %s", soakMB(uint64(growth)), soakRounds, soakMB(soakGrowthLimit))
	}
	darwinFootprint{}.Close()
	darwinSettingsWindow{}.Close()
	soakSettle()
	if hold, err := time.ParseDuration(os.Getenv("GOWINDOWMANAGER_NATIVE_SOAK_HOLD")); err == nil {
		setup.Logf("holding %v for heap or vmmap (pid %d)", hold, os.Getpid())
		fmt.Fprintf(os.Stderr, "soak: holding %v, pid %d\n", hold, os.Getpid())
		spinMainRunLoop(hold)
	}
	soakCheckFocus(setup, "after the soak", before)
}

// soakCheckFocus fails when this process became frontmost or active. The soak runs for
// minutes, so the user may move focus to another application meanwhile; that change is
// logged, and its pid is not this process's.
func soakCheckFocus(r *recorder, label string, before int) {
	pid, ok := darwinCursorSource{}.FrontmostPID()
	switch {
	case ok && pid == os.Getpid():
		r.Errorf("%s: this process became frontmost", label)
	case settingsWindowAppActive():
		r.Errorf("%s: this process is active", label)
	case !ok || pid != before:
		r.Logf("%s: frontmost pid %d (ok %v), was %d; focus moved to another application, not this process", label, pid, ok, before)
	}
}

// soakSettle runs the main run loop until this process lists no on-screen window,
// for at most a second, so the size notice's ordering animation and dispatched hides
// finish.
func soakSettle() {
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		spinMainRunLoop(10 * time.Millisecond)
		if len(ownOnscreenWindows()) == 0 {
			return
		}
	}
}

func soakMB(b uint64) string { return fmt.Sprintf("%.1f MB", float64(b)/(1<<20)) }

// soakInvalid is text cut inside a character, which has no NSString.
const soakInvalid = "cut\xe7\xaa"

// soakStatusMenu sends the whole status menu, alternating between the full menu, a
// menu with every action, the unauthorized menu and one with invalid UTF-8 titles,
// and applies the presentation to the root menu and a submenu as their opening does.
func soakStatusMenu(r *recorder, i int) {
	native := darwinMenuBar{}
	settings := DefaultSettings()
	settings.ShowAllActionsInMenu = i%2 == 0
	settings.ShowAdditionalSizesInMenu = i%3 == 0
	var entries []menuEntry
	switch i % 4 {
	case 0, 1:
		entries = menuBarEntries(settings)
	case 2:
		entries = unauthorizedMenuEntries()
	case 3:
		entries = menuBarEntries(settings)
		for j := range entries {
			if j%5 == 0 {
				entries[j].Title = soakInvalid
				entries[j].KeyEquivalent = soakInvalid
			}
		}
	}
	native.SetMenu(entries)
	state := menuBarState{TodoEnabled: i%2 == 0, TodoApplication: "com.example.todo", HasConfig: true, ShowKeyEquivalents: i%3 != 0, DisabledApps: []string{"com.example.ignored"}}
	native.SetPresenter(func(in menuOpenInput) menuPresentation { return presentMenu(entries, state, in) })
	defer native.SetPresenter(nil)
	in := menuOpenInput{Root: true, Focused: i%2 == 0, FocusedWindowID: uint32(i), BundleID: "com.example.ignored", BundleIDAvailable: true, AppName: "Example", ScreenCount: 2}
	if i%7 == 0 {
		in.BundleID, in.AppName = soakInvalid, soakInvalid
	}
	if n := statusMenuPresentForTest(true, in); n < 0 {
		r.Errorf("iteration %d: the root menu was not presented", i)
	}
	in.Root = false
	if slices.ContainsFunc(entries, func(e menuEntry) bool { return e.Kind == menuEntrySubmenuBegin }) && statusMenuPresentForTest(false, in) < 0 {
		r.Errorf("iteration %d: the menu has no submenu to present", i)
	}
	if i == 0 {
		native.SetMenu(nil)
	}
}

// soakStatusRestart removes the status item and creates it again with a menu.
func soakStatusRestart(r *recorder, i int) {
	native := darwinMenuBar{}
	native.Stop()
	if err := native.Start(); err != nil {
		r.Errorf("iteration %d: %v", i, err)
		return
	}
	native.SetMenu(menuBarEntries(DefaultSettings()))
}

// soakSettingsWindow shows the settings window behind the other windows, updates it
// in place with changed settings, rebuilds its tabs every tenth iteration, queues and
// takes a change, and closes it every few iterations.
func soakSettingsWindow() func(*recorder, int) {
	env := settingsWindowEnv{HasConfig: true, LoginItemAvailable: true}
	base, err := json.Marshal(settingsWindowModelFor(DefaultSettings(), env))
	changed := DefaultSettings()
	changed.GapSize = 12
	changed.FootprintBlur = true
	changed.ShowAllActionsInMenu = true
	inPlace, err2 := json.Marshal(settingsWindowModelFor(changed, env))
	// A model without a configuration file adds the notice, so it rebuilds the tabs.
	rebuilt, err3 := json.Marshal(settingsWindowModelFor(changed, settingsWindowEnv{}))
	native := darwinSettingsWindow{}
	return func(r *recorder, i int) {
		if err != nil || err2 != nil || err3 != nil {
			if i == 0 {
				r.Errorf("model: %v %v %v", err, err2, err3)
			}
			return
		}
		if i%10 == 0 || !settingsWindowVisible() {
			if err := native.Show(base); err != nil {
				r.Errorf("iteration %d: show: %v", i, err)
				return
			}
		}
		switch {
		case i%10 == 5:
			native.Update(rebuilt)
		case i%2 == 0:
			native.Update(inPlace)
		default:
			native.Update(base)
		}
		settingsWindowQueueForTest(settingsIDGapSize, strconv.Itoa(i))
		settingsWindowQueueForTest(soakInvalid, soakInvalid)
		for _, ok := native.Take(); ok; _, ok = native.Take() {
		}
		if i%10 == 9 {
			native.Close()
		}
	}
}

// soakFootprint shows and hides the footprint without its fade, alternating the flat
// and blurred looks and appearances, and closes it every few iterations.
func soakFootprint(r *recorder, i int, visible Rect) {
	s := DefaultSettings()
	s.FootprintFade = false
	s.FootprintBlur = i%2 == 1
	s.BlurAppearance = []int{blurAppearanceDark, blurAppearanceLight}[i/2%2]
	p := footprintPresentationFor(s, footprintAccessibility{})
	target := footprintTarget(visible)
	target.X += float64(i % 40)
	native := darwinFootprint{}
	native.Show(target, p)
	if i%3 == 0 {
		native.Show(Rect{X: target.X + 20, Y: target.Y + 10, Width: target.Width - 40, Height: target.Height - 20}, p)
	}
	_ = native.Accessibility()
	native.Hide()
	if i%10 == 9 {
		native.Close()
	}
}

// soakSizeWarning shows the notice, with the localized title or invalid UTF-8, and
// hides it at once.
func soakSizeWarning(i int, visible Rect) {
	if i%2 == 0 {
		darwinSizeWarning{}.Show(visible)
	} else {
		showSizeWarningText(visible, soakInvalid)
	}
	darwinSizeWarning{}.Hide()
}

// soakStackBadge shows the list with a varying number of rows of this process,
// selects a row, drains its queue and hides it.
func soakStackBadge(r *recorder, i int, visible Rect) {
	native := darwinStackBadge{}
	pid := os.Getpid()
	rows := make([]stackbadge.Row, 1+i%5)
	for j := range rows {
		rows[j] = stackbadge.Row{ID: stackbadge.WindowID(j + 1), PID: pid, Title: fmt.Sprintf("Soak %d.%d", i, j)}
	}
	if i%6 == 0 {
		rows[0].Title = soakInvalid
	}
	frame := stackbadge.ListFrame(stackbadge.Point{X: visible.X + 120, Y: visible.Y + 120}, len(rows), stackbadge.Rect(visible))
	if err := native.Show(rows, 0, frame); err != nil {
		r.Errorf("iteration %d: %v", i, err)
		return
	}
	native.Select(len(rows) - 1)
	for _, ok := native.Take(); ok; _, ok = native.Take() {
	}
	native.Hide()
}

// soakText converts text with valid and invalid UTF-8 through the native helpers that
// take Go strings.
func soakText(r *recorder, i int) {
	if localizedStandardCompare("file 9", "file 10") >= 0 {
		r.Errorf("iteration %d: localizedStandardCompare does not order numerically", i)
	}
	_ = localizedStandardCompare(soakInvalid, "a")
	_ = localizedStandardCompare("é", soakInvalid)
	_ = preferredLanguages()
}

// soakDisplays enumerates the displays and reads the Dock and Space settings.
func soakDisplays(r *recorder, i int) {
	screens, _, err := displays()
	if err != nil || len(screens) == 0 {
		r.Errorf("iteration %d: displays: %v", i, err)
	}
	_, _, _ = dockInfo()
	_ = screensHaveSeparateSpaces()
	_, _, _ = cursorLocation()
	_ = reduceMotionEnabled()
	_ = darwinFootprint{}.Accessibility()
}

// soakWindowList reads the on-screen window list and this process's windows from the
// window server. The reads are read-only.
func soakWindowList(r *recorder, i int) {
	if _, ok := listWindowRecords(0); !ok {
		r.Errorf("iteration %d: the window list is unavailable", i)
	}
	_, _ = visibleSpaceRecords()
	_ = ownOnscreenWindows()
	if i%2 == 0 {
		if id := (darwinCursorSource{}).OwnWindowIDs(); len(id) == 1 {
			_, _ = windowServerFrame(id[0])
		}
	}
}

// soakOwnAccessibility reads this process's own Accessibility windows, bundle
// identifier, launch time and a stack badge title for one of its panels. The
// footprint panel is shown (without the fade) during the reads so that this process
// has a window, whose frame, traits and animation reads (position, size, geometry,
// full screen, minimum size) run too; they only read.
func soakOwnAccessibility(r *recorder, i int, visible Rect) {
	pid := os.Getpid()
	s := DefaultSettings()
	s.FootprintFade = false
	footprint := darwinFootprint{}
	footprint.Show(footprintTarget(visible), footprintPresentationFor(s, footprintAccessibility{}))
	defer footprint.Hide()
	windows := (darwinCursorSource{}).AppWindows(pid)
	if i == 0 {
		r.Logf("own Accessibility windows with the footprint shown: %d", len(windows))
	}
	for _, w := range windows {
		if fw, ok := w.Window.(*focusedWindow); ok {
			_, _ = fw.freshFrame()
			_ = fw.traits()
			if raw, ok := fw.AnimationRaw().(*darwinWindowRaw); ok {
				_, _ = raw.Position()
				_, _ = raw.Size()
				_, _ = raw.Geometry()
				_, _ = raw.FullScreen()
				_, _ = raw.MinimumSize()
				raw.Release()
			}
		}
		w.Window.Close()
	}
	_, _ = pidBundleID(pid)
	_, _ = processLaunchTime(pid)
	var id uint32
	if ids := (darwinCursorSource{}).OwnWindowIDs(); len(ids) == 1 {
		id = ids[0]
	}
	_, _ = darwinStackBadge{}.Title(stackCycleWindow{PID: pid, ID: stackWindowID(id)})
}
