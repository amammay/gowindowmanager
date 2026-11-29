//go:build darwin && cgo

package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNativeWelcome opens the real first-launch welcome window four times and ends it
// each time as a user would: a click on Recommended, a click on Spectacle, the Return
// key, and the close button. The clicks are performClick calls on this process's own
// buttons, the key is an NSEvent handed to the window object, and the close is
// performClose, so nothing is posted to the system and no other application's window
// is touched. Each run goes through runWelcomeOnboarding with a temporary --config, so
// the choice and wasWelcomeDisplayed are written to that file as the listener writes
// them. The window is modal and activates this process, as upstream's does, so the
// check runs only with GOWINDOWMANAGER_NATIVE_WELCOME=1.
func TestNativeWelcome(t *testing.T) {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_WELCOME") != "1" {
		t.Skip("set GOWINDOWMANAGER_NATIVE_WELCOME=1 to open the welcome window")
	}
	require.True(t, (len(welcomeCaseResults)) != (0), "the welcome cases did not run on the main thread")
	for _, c := range welcomeCaseResults {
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

var welcomeCaseResults []panelCaseResult

// AppKit must run on the main thread, which TestMain owns, so the cases run there.
func init() {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_WELCOME") == "1" {
		mainThreadChecks = append(mainThreadChecks, runNativeWelcomeCases)
	}
}

func runNativeWelcomeCases() {
	dir, err := os.MkdirTemp("", "gowindowmanager-welcome")
	if err != nil {
		r := &recorder{}
		r.Errorf("temp dir: %v", err)
		welcomeCaseResults = append(welcomeCaseResults, panelCaseResult{"setup", r})
		return
	}
	defer os.RemoveAll(dir)
	cases := []struct {
		name        string
		press       welcomeTestPress
		recommended bool
	}{
		{"RecommendedButton", welcomeTestRecommended, true},
		{"SpectacleButton", welcomeTestSpectacle, false},
		{"ReturnKey", welcomeTestReturnKey, true},
		{"CloseButton", welcomeTestClose, true},
	}
	for _, c := range cases {
		r := &recorder{}
		path := filepath.Join(dir, c.name+".json")
		welcomeCase(r, path, c.press, c.recommended)
		welcomeCaseResults = append(welcomeCaseResults, panelCaseResult{c.name, r})
	}
}

func welcomeCase(r *recorder, path string, press welcomeTestPress, recommended bool) {
	if err := WriteSettingsFile(path, DefaultSettings()); err != nil {
		r.Fatalf("write %s: %v", path, err)
		return
	}
	start, err := loadListenerConfig(path)
	if err != nil {
		r.Fatalf("load %s: %v", path, err)
		return
	}
	if own := ownOnscreenWindows(); len(own) != 0 {
		r.Errorf("this process has %d on-screen windows before the case: %+v", len(own), own)
	}
	var choice welcomeChoice
	native := welcomeNative{
		run: func() welcomeChoice {
			armWelcomeTest(press, 400*time.Millisecond)
			choice = runWelcomeNative()
			return choice
		},
		write: WriteSettingsFile,
		logf:  r.Logf,
	}
	began := time.Now()
	applied := runWelcomeOnboarding(path, start, true, true, native)
	r.Logf("modal ran %v and returned choice %d", time.Since(began).Round(time.Millisecond), choice)

	want := welcomeRecommended
	switch press {
	case welcomeTestSpectacle:
		want = welcomeSpectacle
	case welcomeTestClose:
		want = welcomeClosed
	}
	if choice != want {
		r.Errorf("choice = %d; want %d", choice, want)
	}

	p, ok := takeWelcomeProbe()
	if !ok {
		r.Fatal("the welcome window recorded no probe inside its modal loop")
		return
	}
	r.Logf("window %d layer %d bounds %s on main screen %s; modal %v key %v active %v",
		p.WindowNumber, p.Layer, panelRect(p.Bounds), panelRect(p.ScreenFrame), p.Modal, p.Key, p.AppActive)
	r.Logf("heading %q, buttons %q and %q (%d buttons in the content view)", p.Heading, p.Recommended, p.Spectacle, p.ButtonCount)
	texts := localizedWelcomeTexts()
	if p.Heading != texts.heading || p.Recommended != texts.recommended || p.Spectacle != texts.spectacle {
		r.Errorf("texts %q / %q / %q; want %q / %q / %q", p.Heading, p.Recommended, p.Spectacle, texts.heading, texts.recommended, texts.spectacle)
	}
	if !p.Modal || !p.Key || !p.AppActive {
		r.Errorf("modal %v, key %v, app active %v; want all true, as upstream activates for its welcome window", p.Modal, p.Key, p.AppActive)
	}
	if !p.Titled || !p.Closable || !p.TitleHidden || !p.TransparentTitlebar {
		r.Errorf("titled %v closable %v title hidden %v transparent titlebar %v; want all true", p.Titled, p.Closable, p.TitleHidden, p.TransparentTitlebar)
	}
	// runModalForWindow raises the window to the modal panel level, as upstream's
	// NSApp.runModal(for:) does.
	if !p.Listed || !p.Onscreen || p.Layer != panelLevelModalPanel {
		r.Errorf("window server: listed %v onscreen %v layer %d; want a listed, on-screen window at the modal panel level %d", p.Listed, p.Onscreen, p.Layer, panelLevelModalPanel)
	}
	if p.Bounds.Width != 380 {
		r.Errorf("width %v; want 380", p.Bounds.Width)
	}
	if mid, screenMid := p.Bounds.X+p.Bounds.Width/2, p.ScreenFrame.X+p.ScreenFrame.Width/2; math.Abs(mid-screenMid) > 1 {
		r.Errorf("horizontal center %v; want the main screen's %v, as NSWindow center places it", mid, screenMid)
	}
	if p.ButtonCount != 2 {
		r.Errorf("%d buttons in the content view; want Recommended and Spectacle only", p.ButtonCount)
	}
	if !p.RecommendedDefault || p.SpectacleDefault || !p.RecommendedHasImage {
		r.Errorf("Recommended default %v with image %v, Spectacle default %v; want Recommended alone as the default button, with the menu bar symbol",
			p.RecommendedDefault, p.RecommendedHasImage, p.SpectacleDefault)
	}

	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline) && len(ownOnscreenWindows()) > 0; {
		spinMainRunLoop(20 * time.Millisecond)
	}
	if own := ownOnscreenWindows(); len(own) != 0 {
		r.Errorf("this process still has on-screen windows after the window ended: %+v", own)
	}

	saved, err := loadListenerConfig(path)
	if err != nil {
		r.Fatalf("reload %s: %v", path, err)
		return
	}
	wantPreset, wantMode := shortcutPresetSpectacle, SubsequentResize
	if recommended {
		wantPreset, wantMode = shortcutPresetRectangleRecommended, SubsequentAcrossMonitor
	}
	r.Logf("saved: wasWelcomeDisplayed %v, shortcutPreset %q, subsequentExecutionMode %v, %d shortcuts",
		saved.WasWelcomeDisplayed, saved.ShortcutPreset, saved.SubsequentExecutionMode, len(saved.Shortcuts))
	if !saved.WasWelcomeDisplayed || saved.ShortcutPreset != wantPreset || saved.SubsequentExecutionMode != wantMode {
		r.Errorf("saved wasWelcomeDisplayed %v, preset %q, mode %v; want true, %q, %v",
			saved.WasWelcomeDisplayed, saved.ShortcutPreset, saved.SubsequentExecutionMode, wantPreset, wantMode)
	}
	wantShortcuts, err := shortcutPresetShortcuts(wantPreset)
	if err != nil {
		r.Fatal(err)
		return
	}
	if len(saved.Shortcuts) != len(wantShortcuts) {
		r.Errorf("saved %d shortcuts; want the %d of the %q preset", len(saved.Shortcuts), len(wantShortcuts), wantPreset)
	}
	if applied.ShortcutPreset != wantPreset || !applied.WasWelcomeDisplayed {
		r.Errorf("the listener would start with preset %q and wasWelcomeDisplayed %v; want %q and true", applied.ShortcutPreset, applied.WasWelcomeDisplayed, wantPreset)
	}
	if shouldShowWelcome(saved, true, true, true) {
		r.Error("the saved file would show the welcome window again at the next launch")
	}
}
