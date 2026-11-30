//go:build darwin && cgo

package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/stackbadge"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNativePanels shows this process's own drag-snap footprint, minimum window size
// notice and stack badge list on the real window server, and checks them with
// CGWindowListCopyWindowInfo filtered to this pid and with the panels' AppKit state:
// the frame and level, that the panel ignores the mouse (the stack badge list takes row
// clicks by design) and never becomes key or activates the process, that only this
// process's own panels appear, the fade samples, and that each hides on time. The
// reduce-motion and reduce-transparency inputs are faked through
// footprintPresentationFor, so no system setting changes. No other application's
// window is touched and no input is synthesized; the frontmost process is read before
// and after each case, and a change fails the case. The panels are visible for a few
// seconds, so the check runs only with GOWINDOWMANAGER_NATIVE_PANELS=1.
func TestNativePanels(t *testing.T) {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_PANELS") != "1" {
		t.Skip("set GOWINDOWMANAGER_NATIVE_PANELS=1 to show the footprint, size notice and stack badge panels")
	}
	require.True(t, (len(panelCaseResults)) != (0), "the panel cases did not run on the main thread")
	for _, c := range panelCaseResults {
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

type panelCaseResult struct {
	name string
	rec  *recorder
}

var panelCaseResults []panelCaseResult

// AppKit must run on the main thread, which TestMain owns, so the cases run there.
func init() {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_PANELS") == "1" {
		mainThreadChecks = append(mainThreadChecks, runNativePanelCases)
	}
}

// Window levels as CGWindowLevelForKey reports them.
const (
	panelLevelFloating   = 3 // NSFloatingWindowLevel
	panelLevelModalPanel = 8 // NSModalPanelWindowLevel
	// panelMaterialFullScreenUI is NSVisualEffectMaterialFullScreenUI.
	panelMaterialFullScreenUI = 15
	panelPointTolerance       = 0.5
)

func runNativePanelCases() {
	screens, _, err := displays()
	if err != nil || len(screens) == 0 {
		r := &recorder{}
		r.Errorf("no displays: %v", err)
		panelCaseResults = append(panelCaseResults, panelCaseResult{"displays", r})
		return
	}
	visible := screens[0].Visible
	cases := []struct {
		name string
		run  func(*recorder, Rect)
	}{
		{"FootprintFlatFade", footprintFlatFadeCase},
		{"FootprintFadeSkipped", footprintFadeSkippedCase},
		{"FootprintBlurAppearance", footprintBlurCase},
		{"SizeWarningNotice", sizeWarningCase},
		{"StackBadgeList", stackBadgeCase},
		{"InvalidUTF8Text", invalidUTF8TextCase},
	}
	for _, c := range cases {
		r := &recorder{}
		before, beforeOK := darwinCursorSource{}.FrontmostPID()
		r.Logf("primary visible frame %s; frontmost pid before %d (ours %d)", panelRect(visible), before, os.Getpid())
		if !beforeOK || before == os.Getpid() {
			r.Errorf("frontmost pid before the case is %d (ok %v); this process must not be frontmost", before, beforeOK)
		}
		if own := ownOnscreenWindows(); len(own) != 0 {
			r.Errorf("this process has %d on-screen windows before the case: %+v", len(own), own)
		}
		c.run(r, visible)
		darwinFootprint{}.Close()
		darwinSizeWarning{}.Hide()
		darwinStackBadge{}.Hide()
		// The size notice's ordering animation keeps it listed briefly.
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline) && len(ownOnscreenWindows()) > 0; {
			spinMainRunLoop(20 * time.Millisecond)
		}
		after, afterOK := darwinCursorSource{}.FrontmostPID()
		r.Logf("frontmost pid after %d", after)
		if !afterOK || after != before {
			r.Errorf("frontmost pid changed from %d to %d", before, after)
		}
		if own := ownOnscreenWindows(); len(own) != 0 {
			r.Errorf("this process still has on-screen windows after the case: %+v", own)
		}
		panelCaseResults = append(panelCaseResults, panelCaseResult{c.name, r})
	}
}

func panelRect(r Rect) string {
	return fmt.Sprintf("%g,%g %gx%g", r.X, r.Y, r.Width, r.Height)
}

func panelRectNear(a, b Rect, tolerance float64) bool {
	return math.Abs(a.X-b.X) <= tolerance && math.Abs(a.Y-b.Y) <= tolerance &&
		math.Abs(a.Width-b.Width) <= tolerance && math.Abs(a.Height-b.Height) <= tolerance
}

// onlyPanel checks that the window server lists exactly the given panels of this
// process on screen, front to back in that order, and returns the listing.
func onlyPanels(r *recorder, label string, numbers ...uint32) []ownWindow {
	own := ownOnscreenWindows()
	got := make([]uint32, len(own))
	for i, w := range own {
		got[i] = w.Number
	}
	if !slices.Equal(got, numbers) {
		r.Errorf("%s: on-screen windows of this process are %v; want only %v", label, got, numbers)
	}
	return own
}

// checkPanelWindow checks one listed panel's frame, level and window alpha.
func checkPanelWindow(r *recorder, label string, w ownWindow, frame Rect, level int) {
	r.Logf("%s: window %d layer %d alpha %g bounds %s", label, w.Number, w.Layer, w.Alpha, panelRect(w.Bounds))
	if !panelRectNear(w.Bounds, frame, panelPointTolerance) {
		r.Errorf("%s: window server bounds %s; want %s", label, panelRect(w.Bounds), panelRect(frame))
	}
	if w.Layer != level {
		r.Errorf("%s: window layer %d; want %d", label, w.Layer, level)
	}
	if w.Alpha != 1 {
		r.Errorf("%s: window alpha %g; want 1 (the fade is the content's opacity)", label, w.Alpha)
	}
}

// checkInert checks that a panel is a non-activating panel that is not key or main and
// has not activated the process. ignoresMouse is the expected mouse state.
func checkInert(r *recorder, label string, p panelProbe, ignoresMouse bool) {
	if !p.Nonactivating {
		r.Errorf("%s: panel is not a non-activating panel", label)
	}
	if p.Key || p.Main {
		r.Errorf("%s: panel is key %v, main %v; want neither", label, p.Key, p.Main)
	}
	if p.AppActive {
		r.Errorf("%s: showing the panel activated this process", label)
	}
	if p.IgnoresMouse != ignoresMouse {
		r.Errorf("%s: ignoresMouseEvents %v; want %v", label, p.IgnoresMouse, ignoresMouse)
	}
}

type opacitySample struct {
	at      time.Duration
	opacity float64
	listed  bool
}

// sampleFootprint samples the footprint's content opacity and whether the window server
// lists it on screen, every 8 ms for up to d, starting at start, and stops early once
// stop reports true.
func sampleFootprint(start time.Time, d time.Duration, stop func(opacitySample) bool) []opacitySample {
	var samples []opacitySample
	for {
		p, _ := probePanel(panelFootprint)
		listed := false
		for _, w := range ownOnscreenWindows() {
			if w.Number == p.WindowNumber {
				listed = true
			}
		}
		s := opacitySample{at: time.Since(start), opacity: p.ContentOpacity, listed: listed}
		samples = append(samples, s)
		if stop(s) || s.at >= d {
			return samples
		}
		spinMainRunLoop(8 * time.Millisecond)
	}
}

func fmtSamples(samples []opacitySample) string {
	var b strings.Builder
	for _, s := range samples {
		listed := ""
		if !s.listed {
			listed = " (off)"
		}
		fmt.Fprintf(&b, " %dms=%.3f%s", s.at.Milliseconds(), s.opacity, listed)
	}
	return strings.TrimSpace(b.String())
}

// checkFadeIn checks a sampled fade from 0 to target over about fadeIn seconds.
func checkFadeIn(r *recorder, label string, samples []opacitySample, target, fadeIn float64) {
	r.Logf("%s fade in: %s", label, fmtSamples(samples))
	intermediate, reached := 0, time.Duration(-1)
	last := -1.0
	for _, s := range samples {
		if s.opacity > 0.02*target && s.opacity < 0.98*target {
			intermediate++
		}
		if s.opacity < last-0.001 {
			r.Errorf("%s: fade-in opacity fell from %.3f to %.3f at %v", label, last, s.opacity, s.at)
		}
		last = s.opacity
		if reached < 0 && math.Abs(s.opacity-target) < 0.001 {
			reached = s.at
		}
		if !s.listed {
			r.Errorf("%s: panel was not on screen at %v during the fade-in", label, s.at)
		}
	}
	if intermediate < 2 {
		r.Errorf("%s: %d intermediate opacity samples during the fade-in; want at least 2", label, intermediate)
	}
	minDuration := time.Duration(fadeIn * 0.6 * float64(time.Second))
	maxDuration := time.Duration((fadeIn + 0.1) * float64(time.Second))
	if reached < minDuration || reached > maxDuration {
		r.Errorf("%s: opacity reached %.3f at %v; want between %v and %v", label, target, reached, minDuration, maxDuration)
	}
}

// checkFadeOut checks a sampled fade to 0 that orders the panel out about fadeOut
// seconds after the hide.
func checkFadeOut(r *recorder, label string, samples []opacitySample, target, fadeOut float64) {
	r.Logf("%s fade out: %s", label, fmtSamples(samples))
	intermediate, gone := 0, time.Duration(-1)
	for _, s := range samples {
		if s.listed && s.opacity > 0.02*target && s.opacity < 0.98*target {
			intermediate++
		}
		if gone < 0 && !s.listed {
			gone = s.at
		}
	}
	if intermediate < 2 {
		r.Errorf("%s: %d intermediate opacity samples during the fade-out; want at least 2", label, intermediate)
	}
	minDuration := time.Duration(fadeOut * 0.6 * float64(time.Second))
	maxDuration := time.Duration((fadeOut + 0.15) * float64(time.Second))
	if gone < minDuration || gone > maxDuration {
		r.Errorf("%s: panel left the window list at %v; want between %v and %v", label, gone, minDuration, maxDuration)
	}
}

// footprintTarget is the zone the footprint cases show: inside the primary visible
// frame, away from the edges.
func footprintTarget(visible Rect) Rect {
	return Rect{X: visible.X + 200, Y: visible.Y + 150, Width: 400, Height: 300}
}

// footprintFlatFadeCase shows the default footprint, which fades in for 0.12 s to 0.3
// and out for 0.09 s, at the zone's exact frame.
func footprintFlatFadeCase(r *recorder, visible Rect) {
	p := footprintPresentationFor(DefaultSettings(), footprintAccessibility{})
	if p.UsesBlur || !p.Fades || p.Alpha != footprintAlphaWithoutBlur {
		r.Errorf("default presentation %+v; want a flat 0.3 footprint that fades", p)
		return
	}
	target := footprintTarget(visible)
	start := time.Now()
	darwinFootprint{}.Show(target, p)
	samples := sampleFootprint(start, 400*time.Millisecond, func(s opacitySample) bool {
		return s.at > 250*time.Millisecond && math.Abs(s.opacity-p.Alpha) < 0.001
	})
	probe, ok := probePanel(panelFootprint)
	if !ok {
		r.Error("the footprint panel was not created")
		return
	}
	checkFadeIn(r, "flat", samples, p.Alpha, p.FadeInSeconds)
	checkInert(r, "flat", probe, true)
	if probe.Level != panelLevelModalPanel || probe.BlurShown || probe.WindowAlpha != 1 {
		r.Errorf("flat: level %d, blur shown %v, window alpha %g; want %d, false, 1", probe.Level, probe.BlurShown, probe.WindowAlpha, panelLevelModalPanel)
	}
	if probe.BorderWidth != footprintBorderWidthWithoutBlur || probe.Fill.Alpha != 1 {
		r.Errorf("flat: border %g, fill %+v; want border 2 and an opaque fill", probe.BorderWidth, probe.Fill)
	}
	if own := onlyPanels(r, "flat", probe.WindowNumber); len(own) == 1 {
		checkPanelWindow(r, "flat", own[0], target, panelLevelModalPanel)
	}

	start = time.Now()
	darwinFootprint{}.Hide()
	samples = sampleFootprint(start, 500*time.Millisecond, func(s opacitySample) bool { return !s.listed })
	checkFadeOut(r, "flat", samples, p.Alpha, p.FadeOutSeconds)
	if probe, _ := probePanel(panelFootprint); probe.Visible {
		r.Error("flat: the footprint is still visible after the fade-out")
	}
}

// footprintFadeSkippedCase checks that the footprint shows and hides at once when the
// fade is off: with footprintFade false, and with reduce motion or reduce transparency
// faked in the accessibility input.
func footprintFadeSkippedCase(r *recorder, visible Rect) {
	noFade := DefaultSettings()
	noFade.FootprintFade = false
	blur := DefaultSettings()
	blur.FootprintBlur = true
	variants := []struct {
		label string
		s     SettingsSnapshot
		a     footprintAccessibility
	}{
		{"footprintFade false", noFade, footprintAccessibility{}},
		{"reduce motion (faked)", DefaultSettings(), footprintAccessibility{ReduceMotion: true}},
		{"blur with reduce transparency (faked)", blur, footprintAccessibility{ReduceTransparency: true}},
	}
	target := footprintTarget(visible)
	for _, v := range variants {
		p := footprintPresentationFor(v.s, v.a)
		if p.Fades || p.FadeInSeconds != 0 || p.FadeOutSeconds != 0 || p.UsesBlur {
			r.Errorf("%s: presentation %+v; want no fade and no blur", v.label, p)
			continue
		}
		start := time.Now()
		darwinFootprint{}.Show(target, p)
		probe, _ := probePanel(panelFootprint)
		shown := time.Since(start)
		samples := sampleFootprint(start, 60*time.Millisecond, func(opacitySample) bool { return false })
		r.Logf("%s show: probe at %v opacity %.3f; %s", v.label, shown, probe.ContentOpacity, fmtSamples(samples))
		for _, s := range append([]opacitySample{{at: shown, opacity: probe.ContentOpacity, listed: true}}, samples...) {
			if math.Abs(s.opacity-p.Alpha) > 0.001 || !s.listed {
				r.Errorf("%s: opacity %.3f (listed %v) at %v; want %.3f from the show", v.label, s.opacity, s.listed, s.at, p.Alpha)
				break
			}
		}
		checkInert(r, v.label, probe, true)
		if own := onlyPanels(r, v.label, probe.WindowNumber); len(own) == 1 {
			checkPanelWindow(r, v.label, own[0], target, panelLevelModalPanel)
		}
		start = time.Now()
		darwinFootprint{}.Hide()
		gone := time.Since(start)
		listed := slices.ContainsFunc(ownOnscreenWindows(), func(w ownWindow) bool { return w.Number == probe.WindowNumber })
		r.Logf("%s hide: returned after %v, listed afterwards %v", v.label, gone, listed)
		if listed || gone > 30*time.Millisecond {
			r.Errorf("%s: the hide took %v and left the panel listed %v; want it gone at once", v.label, gone, listed)
		}
	}
}

// footprintBlurCase shows the blurred footprint with a dark and then a light
// blurAppearance and a 0.25 tint, checks the material, appearance, fill, the padded
// frame and the fade to full opacity, and then holds it below this process's size
// notice, as completionForSnap holds it below the dragged window.
func footprintBlurCase(r *recorder, visible Rect) {
	target := footprintTarget(visible)
	padded := Rect{X: target.X - 96, Y: target.Y - 96, Width: target.Width + 192, Height: target.Height + 192}
	for _, v := range []struct {
		label      string
		appearance int
		dark       bool
	}{{"blur dark", blurAppearanceDark, true}, {"blur light", blurAppearanceLight, false}} {
		s := DefaultSettings()
		s.FootprintBlur = true
		s.BlurAppearance = v.appearance
		s.FootprintAlpha = footprintFloat(0.25)
		p := footprintPresentationFor(s, footprintAccessibility{})
		if !p.UsesBlur || p.Alpha != 1 || !p.Fades || p.BlurAppearance != v.appearance {
			r.Errorf("%s: presentation %+v; want blur at opacity 1 with a fade", v.label, p)
			continue
		}
		start := time.Now()
		darwinFootprint{}.Show(target, p)
		samples := sampleFootprint(start, 400*time.Millisecond, func(s opacitySample) bool {
			return s.at > 250*time.Millisecond && math.Abs(s.opacity-1) < 0.001
		})
		checkFadeIn(r, v.label, samples, 1, p.FadeInSeconds)
		probe, _ := probePanel(panelFootprint)
		checkInert(r, v.label, probe, true)
		r.Logf("%s: material %d, blur shown %v, dark %v, appearance set %v, fill %+v, border %g", v.label, probe.BlurMaterial, probe.BlurShown, probe.Dark, probe.AppearanceSet, probe.Fill, probe.BorderWidth)
		if !probe.BlurShown || probe.BlurMaterial != panelMaterialFullScreenUI {
			r.Errorf("%s: blur shown %v with material %d; want the full-screen UI material", v.label, probe.BlurShown, probe.BlurMaterial)
		}
		if !probe.AppearanceSet || probe.Dark != v.dark {
			r.Errorf("%s: appearance set %v, dark %v; want set and dark %v", v.label, probe.AppearanceSet, probe.Dark, v.dark)
		}
		index := footprintLight
		if v.dark {
			index = footprintDark
		}
		want := p.Fill[index]
		if math.Abs(probe.Fill.Red-want.Red) > 0.05 || math.Abs(probe.Fill.Green-want.Green) > 0.05 ||
			math.Abs(probe.Fill.Blue-want.Blue) > 0.05 || math.Abs(probe.Fill.Alpha-want.Alpha) > 0.01 {
			r.Errorf("%s: fill %+v; want %+v", v.label, probe.Fill, want)
		}
		if probe.BorderWidth != footprintBorderWidthWithBlur {
			r.Errorf("%s: border %g; want %d", v.label, probe.BorderWidth, footprintBorderWidthWithBlur)
		}
		if own := onlyPanels(r, v.label, probe.WindowNumber); len(own) == 1 {
			checkPanelWindow(r, v.label, own[0], padded, panelLevelModalPanel)
		}
		start = time.Now()
		darwinFootprint{}.Hide()
		samples = sampleFootprint(start, 500*time.Millisecond, func(s opacitySample) bool { return !s.listed })
		checkFadeOut(r, v.label, samples, 1, p.FadeOutSeconds)
	}

	// Hold: the blurred footprint moves to the level of the window it is held below,
	// drops its shadow, and the next hide is immediate.
	s := DefaultSettings()
	s.FootprintBlur = true
	p := footprintPresentationFor(s, footprintAccessibility{})
	darwinSizeWarning{}.Show(visible)
	darwinFootprint{}.Show(target, p)
	spinMainRunLoop(200 * time.Millisecond)
	notice, _ := probePanel(panelSizeWarning)
	if !(darwinFootprint{}).Hold(notice.WindowNumber) {
		r.Error("hold: rg_footprint_hold refused this process's size notice window")
		return
	}
	probe, _ := probePanel(panelFootprint)
	own := onlyPanels(r, "hold", notice.WindowNumber, probe.WindowNumber)
	r.Logf("hold: level %d, blur shown %v, windows %+v", probe.Level, probe.BlurShown, own)
	if probe.Level != panelLevelFloating || probe.BlurShown {
		r.Errorf("hold: level %d, shadow and blur shown %v; want level %d with the shadow hidden", probe.Level, probe.BlurShown, panelLevelFloating)
	}
	for _, w := range own {
		if w.Number == probe.WindowNumber && w.Layer != panelLevelFloating {
			r.Errorf("hold: window server layer %d; want %d", w.Layer, panelLevelFloating)
		}
	}
	start := time.Now()
	darwinFootprint{}.Hide()
	gone := time.Since(start)
	listed := slices.ContainsFunc(ownOnscreenWindows(), func(w ownWindow) bool { return w.Number == probe.WindowNumber })
	r.Logf("hold: hide returned after %v, listed afterwards %v", gone, listed)
	if listed {
		r.Error("hold: a held footprint was still listed after the hide; want it gone at once")
	}
	darwinSizeWarning{}.Hide()
}

// sizeWarningCase shows the notice, shows it again 1.5 s later as a newer notice
// replaces it, and checks that it hides 3 s after the newer show, at its frame 32
// points above the bottom of the visible frame; then that a hide removes it at once.
// The panel keeps AppKit's default ordering animation, as upstream's WindowSizeWarning
// does, so the window alpha is sampled while it is ordered in and out.
func sizeWarningCase(r *recorder, visible Rect) {
	native := darwinSizeWarning{}
	start := time.Now()
	native.Show(visible)
	probe, ok := probePanel(panelSizeWarning)
	if !ok || !probe.Visible {
		r.Error("the size notice was not shown")
		return
	}
	checkInert(r, "notice", probe, true)
	if probe.CanBecomeKey || probe.Level != panelLevelFloating {
		r.Errorf("notice: can become key %v, level %d; want false, %d", probe.CanBecomeKey, probe.Level, panelLevelFloating)
	}
	in := sampleNotice(start, probe.WindowNumber, 600*time.Millisecond, func(s alphaSample) bool { return s.listed && s.alpha == 1 })
	r.Logf("notice order in, window alpha: %s", fmtAlpha(in))
	if last := in[len(in)-1]; !last.listed || last.alpha != 1 {
		r.Errorf("notice: window alpha %g (listed %v) %v after the show; want 1", last.alpha, last.listed, last.at)
	}
	own := onlyPanels(r, "notice", probe.WindowNumber)
	if len(own) == 1 {
		b := own[0].Bounds
		r.Logf("notice: window %d layer %d alpha %g bounds %s", own[0].Number, own[0].Layer, own[0].Alpha, panelRect(b))
		wantY := visible.Y + visible.Height - 32 - 48
		if b.Height != 48 || math.Abs(b.Y-wantY) > panelPointTolerance ||
			math.Abs(b.X+b.Width/2-(visible.X+visible.Width/2)) > 1 || b.Width <= 0 || b.Width > visible.Width-32 {
			r.Errorf("notice: bounds %s; want 48 high at y %g, centered on %g, at most %g wide", panelRect(b), wantY, visible.X+visible.Width/2, visible.Width-32)
		}
		if own[0].Layer != panelLevelFloating {
			r.Errorf("notice: layer %d; want %d", own[0].Layer, panelLevelFloating)
		}
	}

	spinMainRunLoop(1500*time.Millisecond - time.Since(start))
	replaced := time.Now()
	native.Show(visible)
	var hidden time.Duration = -1
	for time.Since(replaced) < 4500*time.Millisecond {
		spinMainRunLoop(10 * time.Millisecond)
		if p, _ := probePanel(panelSizeWarning); !p.Visible {
			hidden = time.Since(replaced)
			break
		}
		onlyPanelsQuiet(r, "notice while shown", probe.WindowNumber)
	}
	out := sampleNotice(replaced, probe.WindowNumber, hidden+time.Second, func(s alphaSample) bool { return !s.listed })
	gone := out[len(out)-1].at
	r.Logf("notice: replaced 1.5 s after the first show; ordered out %v after the newer show; window alpha until it left the list: %s", hidden, fmtAlpha(out))
	if hidden < 2950*time.Millisecond || hidden > 3150*time.Millisecond {
		r.Errorf("notice: ordered out %v after the newer show; want 3 s (the first show's dismissal must not hide it)", hidden)
	}
	if out[len(out)-1].listed || gone-hidden > 500*time.Millisecond {
		r.Errorf("notice: still listed %v after it was ordered out", gone-hidden)
	}

	start = time.Now()
	native.Show(visible)
	spinMainRunLoop(300 * time.Millisecond)
	native.Hide()
	if p, _ := probePanel(panelSizeWarning); p.Visible {
		r.Error("notice: still visible right after rg_size_warning_hide")
	}
	out = sampleNotice(start, probe.WindowNumber, 1500*time.Millisecond, func(s alphaSample) bool { return !s.listed })
	r.Logf("notice: hidden by rg_size_warning_hide at 300ms; window alpha until it left the list: %s", fmtAlpha(out))
	if out[len(out)-1].listed || out[len(out)-1].at > 800*time.Millisecond {
		r.Errorf("notice: left the window list %v after the show, 300 ms after the hide; want within 500 ms of the hide", out[len(out)-1].at)
	}
	// The cancelled dismissal of that show must not bring anything back when it fires.
	spinMainRunLoop(3 * time.Second)
	onlyPanels(r, "notice after the cancelled dismissal")
}

type alphaSample struct {
	at     time.Duration
	alpha  float64
	listed bool
}

// sampleNotice samples the window server alpha of window number every 10 ms for up
// to d, starting at start, and stops early once stop reports true.
func sampleNotice(start time.Time, number uint32, d time.Duration, stop func(alphaSample) bool) []alphaSample {
	var samples []alphaSample
	for {
		s := alphaSample{at: time.Since(start)}
		for _, w := range ownOnscreenWindows() {
			if w.Number == number {
				s.alpha, s.listed = w.Alpha, true
			}
		}
		samples = append(samples, s)
		if stop(s) || s.at >= d {
			return samples
		}
		spinMainRunLoop(10 * time.Millisecond)
	}
}

func fmtAlpha(samples []alphaSample) string {
	var b strings.Builder
	for _, s := range samples {
		if s.listed {
			fmt.Fprintf(&b, " %dms=%.3f", s.at.Milliseconds(), s.alpha)
		} else {
			fmt.Fprintf(&b, " %dms=off", s.at.Milliseconds())
		}
	}
	return strings.TrimSpace(b.String())
}

// onlyPanelsQuiet is onlyPanels without the listing, reporting the first mismatch only.
func onlyPanelsQuiet(r *recorder, label string, numbers ...uint32) {
	if len(r.fails) > 0 && strings.HasPrefix(r.fails[len(r.fails)-1], label) {
		return
	}
	onlyPanels(r, label, numbers...)
}

// stackBadgeCase shows the list with three rows of this process at its upstream frame.
// The list takes row clicks, so it does not ignore the mouse, but it never becomes key
// or activates the process on show, and a hide removes it at once.
func stackBadgeCase(r *recorder, visible Rect) {
	native := darwinStackBadge{}
	pid := os.Getpid()
	rows := []stackbadge.Row{{ID: 1, PID: pid, Title: "Panel smoke 1"}, {ID: 2, PID: pid, Title: "Panel smoke 2"}, {ID: 3, PID: pid, Title: "Panel smoke 3"}}
	frame := stackbadge.ListFrame(stackbadge.Point{X: visible.X + 120, Y: visible.Y + 120}, len(rows), stackbadge.Rect(visible))
	if err := native.Show(rows, 0, frame); err != nil {
		r.Errorf("show: %v", err)
		return
	}
	native.Select(1)
	spinMainRunLoop(150 * time.Millisecond)
	probe, ok := probePanel(panelStackBadge)
	if !ok || !probe.Visible || !native.Visible() {
		r.Error("the stack badge list was not shown")
		return
	}
	checkInert(r, "list", probe, false)
	if native.IsKey() || !probe.CanBecomeKey || probe.Level != panelLevelFloating || probe.Rows != len(rows) {
		r.Errorf("list: key %v, can become key %v, level %d, rows %d; want not key, can become key, %d, %d", native.IsKey(), probe.CanBecomeKey, probe.Level, probe.Rows, panelLevelFloating, len(rows))
	}
	if own := onlyPanels(r, "list", probe.WindowNumber); len(own) == 1 {
		checkPanelWindow(r, "list", own[0], Rect(frame), panelLevelFloating)
	}
	if event, ok := native.Take(); ok {
		r.Errorf("list: an event was queued with no input: %+v", event)
	}
	native.Hide()
	if native.Visible() || slices.ContainsFunc(ownOnscreenWindows(), func(w ownWindow) bool { return w.Number == probe.WindowNumber }) {
		r.Error("list: still shown right after the hide")
	}
}

// invalidUTF8TextCase gives the panels text that is not valid UTF-8, such as a name
// cut inside a character. Without the native guards AppKit raises on the nil string
// and the process aborts.
func invalidUTF8TextCase(r *recorder, visible Rect) {
	rows := []stackbadge.Row{{ID: 1, PID: os.Getpid(), Title: "cut\xe7\xaa"}}
	if err := (darwinStackBadge{}).Show(rows, 0, stackbadge.Rect{X: visible.X + 40, Y: visible.Y + 40, Width: 240, Height: 30}); err != nil {
		r.Errorf("stack badge: %v", err)
	}
	showSizeWarningText(visible, "cut\xe7\xaa")
	spinMainRunLoop(50 * time.Millisecond)
}
