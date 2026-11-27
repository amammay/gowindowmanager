package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// onboardingRig records the native calls of an accessibility wait. trustAfter is
// the number of trust polls that report untrusted before access is granted; a
// negative value means it is never granted.
type onboardingRig struct {
	trustAfter int
	trustPolls int
	prompts    int
	pumps      int
	clicks     []menuBarClick
	opened     int
	openErr    error
	logs       []string
	onPump     func(r *onboardingRig)
}

func (r *onboardingRig) wait(ctx context.Context) (bool, error) {
	return awaitAccessibility(ctx, accessibilityWait{
		trusted: func() bool {
			r.trustPolls++
			return r.trustAfter >= 0 && r.trustPolls > r.trustAfter
		},
		prompt: func() { r.prompts++ },
		pump: func(d time.Duration) {
			if d != accessibilityPollInterval {
				panic("unexpected poll interval")
			}
			r.pumps++
			if r.onPump != nil {
				r.onPump(r)
			}
		},
		take: func() (menuBarClick, bool) {
			if len(r.clicks) == 0 {
				return menuBarClick{}, false
			}
			click := r.clicks[0]
			r.clicks = r.clicks[1:]
			return click, true
		},
		openSettings: func() error {
			r.opened++
			return r.openErr
		},
		interval: accessibilityPollInterval,
		logf: func(format string, args ...any) {
			r.logs = append(r.logs, fmt.Sprintf(format, args...))
		},
	})
}

func TestAccessibilityWaitProceedsWhenTrustedAfterPolls(t *testing.T) {
	r := &onboardingRig{trustAfter: 3}
	trusted, err := r.wait(context.Background())
	if err != nil || !trusted {
		t.Fatalf("wait = %v, %v; want trusted", trusted, err)
	}
	if r.trustPolls != 4 || r.pumps != 3 {
		t.Fatalf("trust polls=%d pumps=%d, want 4 and 3", r.trustPolls, r.pumps)
	}
	if r.prompts != 1 {
		t.Fatalf("prompt called %d times, want 1", r.prompts)
	}
	if len(r.logs) != 1 || r.logs[0] != accessibilityWaitingLine {
		t.Fatalf("logs = %q, want the waiting line once", r.logs)
	}
}

// A trusted process needs no wait, so nothing is pumped.
func TestAccessibilityWaitTrustedAtOnceDoesNotPump(t *testing.T) {
	r := &onboardingRig{trustAfter: 0}
	trusted, err := r.wait(context.Background())
	if err != nil || !trusted || r.pumps != 0 {
		t.Fatalf("trusted=%v err=%v pumps=%d", trusted, err, r.pumps)
	}
}

func TestAccessibilityWaitQuitStopsCleanly(t *testing.T) {
	r := &onboardingRig{trustAfter: -1}
	r.onPump = func(r *onboardingRig) {
		if r.pumps == 2 {
			r.clicks = append(r.clicks, menuBarClick{Tag: menuTagQuit})
		}
	}
	trusted, err := r.wait(context.Background())
	if err != nil || trusted {
		t.Fatalf("wait = %v, %v; want a clean stop", trusted, err)
	}
	if r.pumps != 2 {
		t.Fatalf("pumps = %d, want the wait to end on the Quit click", r.pumps)
	}
}

func TestAccessibilityWaitContextCancelReturns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &onboardingRig{trustAfter: -1}
	r.onPump = func(r *onboardingRig) {
		if r.pumps == 1 {
			cancel()
		}
	}
	trusted, err := r.wait(ctx)
	if err != nil || trusted {
		t.Fatalf("wait = %v, %v; want a clean stop on cancel", trusted, err)
	}
	if r.pumps != 1 {
		t.Fatalf("pumps = %d, want no pump after cancel", r.pumps)
	}
}

func TestAccessibilityWaitAuthorizeOpensSettingsAndKeepsWaiting(t *testing.T) {
	r := &onboardingRig{trustAfter: 2}
	r.onPump = func(r *onboardingRig) {
		if r.pumps == 1 {
			r.clicks = append(r.clicks, menuBarClick{Tag: menuTagAuthorize}, menuBarClick{Tag: menuTagUnauthorizedTitle})
		}
	}
	trusted, err := r.wait(context.Background())
	if err != nil || !trusted {
		t.Fatalf("wait = %v, %v; want trusted", trusted, err)
	}
	if r.opened != 1 {
		t.Fatalf("opener called %d times, want 1", r.opened)
	}
}

func TestAccessibilityWaitOpenFailureIsLoggedAndWaitContinues(t *testing.T) {
	r := &onboardingRig{trustAfter: 1, openErr: errors.New("no workspace")}
	r.onPump = func(r *onboardingRig) {
		if r.pumps == 1 {
			r.clicks = append(r.clicks, menuBarClick{Tag: menuTagAuthorize})
		}
	}
	trusted, err := r.wait(context.Background())
	if err != nil || !trusted {
		t.Fatalf("wait = %v, %v; want trusted", trusted, err)
	}
	if len(r.logs) != 2 {
		t.Fatalf("logs = %q, want the waiting line and the open failure", r.logs)
	}
}

func TestAccessibilityWaitPromptsOnlyOnce(t *testing.T) {
	r := &onboardingRig{trustAfter: 5}
	if trusted, err := r.wait(context.Background()); err != nil || !trusted {
		t.Fatalf("wait = %v, %v", trusted, err)
	}
	if r.prompts != 1 || r.pumps != 5 {
		t.Fatalf("prompts=%d pumps=%d", r.prompts, r.pumps)
	}
}

func TestMenuBarShowUnauthorizedReplacesMenuUntilAuthorized(t *testing.T) {
	native := &fakeMenuBar{}
	session := newActionSession(menuTestSettings())
	c := &menuBarController{native: native, session: session}
	c.ShowUnauthorized()
	if len(native.menus) != 0 {
		t.Fatal("ShowUnauthorized changed the menu before the status item started")
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	c.ShowUnauthorized()
	if len(native.menus) != 1 {
		t.Fatalf("menus sent = %d, want 1", len(native.menus))
	}
	got := native.menus[0]
	want := []struct {
		tag      int
		disabled bool
	}{{menuTagUnauthorizedTitle, true}, {menuTagAuthorize, false}, {menuTagSeparatorUnauthorized, false}, {menuTagQuit, false}}
	if len(got) != len(want) {
		t.Fatalf("unauthorized menu has %d entries, want %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Tag != w.tag || got[i].Disabled != w.disabled {
			t.Fatalf("entry %d = tag %d disabled %v, want tag %d disabled %v", i, got[i].Tag, got[i].Disabled, w.tag, w.disabled)
		}
	}
	if got[2].Kind != menuEntrySeparator {
		t.Fatalf("entry 2 kind = %v, want a separator", got[2].Kind)
	}
	// A reload while access is missing keeps the unauthorized menu.
	c.Sync(menuTestSettings())
	if len(native.menus) != 1 {
		t.Fatalf("Sync replaced the unauthorized menu: %d menus", len(native.menus))
	}
	c.ShowAuthorized()
	if !hasMenuTag(native.menus[len(native.menus)-1], menuTagIgnoreApp) || len(native.menus) != 2 {
		t.Fatalf("ShowAuthorized did not send the main menu: %d menus", len(native.menus))
	}
}

func hasMenuTag(entries []menuEntry, tag int) bool {
	for _, e := range entries {
		if e.Tag == tag {
			return true
		}
	}
	return false
}

// TestMenuBarAuthorizeOpensSettingsWhileListening covers the unauthorized menu shown
// after access is revoked in a running listener: Authorize opens System Settings
// through the controller, and a failure is logged without ending the listener.
func TestMenuBarAuthorizeOpensSettingsWhileListening(t *testing.T) {
	var opens int
	var openErr error
	var logged []string
	c := &menuBarController{
		native:            &fakeMenuBar{},
		session:           newActionSession(menuTestSettings()),
		openAccessibility: func() error { opens++; return openErr },
		logf:              func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) },
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	c.ShowUnauthorized()
	if err := c.handle(menuBarClick{Tag: menuTagAuthorize}); err != nil {
		t.Fatalf("Authorize = %v", err)
	}
	if opens != 1 {
		t.Fatalf("opens = %d, want 1", opens)
	}
	openErr = errors.New("no System Settings")
	if err := c.handle(menuBarClick{Tag: menuTagAuthorize}); err != nil {
		t.Fatalf("Authorize with a failing open = %v, want nil", err)
	}
	if opens != 2 || len(logged) != 1 || !strings.Contains(logged[0], "no System Settings") {
		t.Fatalf("opens=%d logged=%q", opens, logged)
	}
	// Without a backend the item does nothing.
	c.openAccessibility = nil
	if err := c.handle(menuBarClick{Tag: menuTagAuthorize}); err != nil {
		t.Fatalf("Authorize without a backend = %v", err)
	}
}
