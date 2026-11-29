package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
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
	require.Falsef(t, err != nil || !trusted, "wait = %v, %v; want trusted", trusted, err)
	if r.trustPolls != 4 || r.pumps != 3 {
		require.FailNowf(t, "test failure", "trust polls=%d pumps=%d, want 4 and 3", r.trustPolls, r.pumps)
	}
	if r.prompts != 1 {
		require.FailNowf(t, "test failure", "prompt called %d times, want 1", r.prompts)
	}
	if len(r.logs) != 1 || r.logs[0] != accessibilityWaitingLine {
		require.FailNowf(t, "test failure", "logs = %q, want the waiting line once", r.logs)
	}
}

// A trusted process needs no wait, so nothing is pumped.
func TestAccessibilityWaitTrustedAtOnceDoesNotPump(t *testing.T) {
	r := &onboardingRig{trustAfter: 0}
	trusted, err := r.wait(context.Background())
	if err != nil || !trusted || r.pumps != 0 {
		require.FailNowf(t, "test failure", "trusted=%v err=%v pumps=%d", trusted, err, r.pumps)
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
	require.Falsef(t, err != nil || trusted, "wait = %v, %v; want a clean stop", trusted, err)
	if r.pumps != 2 {
		require.FailNowf(t, "test failure", "pumps = %d, want the wait to end on the Quit click", r.pumps)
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
	require.Falsef(t, err != nil || trusted, "wait = %v, %v; want a clean stop on cancel", trusted, err)
	if r.pumps != 1 {
		require.FailNowf(t, "test failure", "pumps = %d, want no pump after cancel", r.pumps)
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
	require.Falsef(t, err != nil || !trusted, "wait = %v, %v; want trusted", trusted, err)
	if r.opened != 1 {
		require.FailNowf(t, "test failure", "opener called %d times, want 1", r.opened)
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
	require.Falsef(t, err != nil || !trusted, "wait = %v, %v; want trusted", trusted, err)
	if len(r.logs) != 2 {
		require.FailNowf(t, "test failure", "logs = %q, want the waiting line and the open failure", r.logs)
	}
}

func TestAccessibilityWaitPromptsOnlyOnce(t *testing.T) {
	r := &onboardingRig{trustAfter: 5}
	{
		trusted, err := r.wait(context.Background())
		require.Falsef(t, err != nil || !trusted, "wait = %v, %v", trusted, err)
	}
	if r.prompts != 1 || r.pumps != 5 {
		require.FailNowf(t, "test failure", "prompts=%d pumps=%d", r.prompts, r.pumps)
	}
}

func TestMenuBarShowUnauthorizedReplacesMenuUntilAuthorized(t *testing.T) {
	native := &fakeMenuBar{}
	session := newActionSession(menuTestSettings())
	c := &menuBarController{native: native, session: session}
	c.ShowUnauthorized()
	require.Len(t, native.menus, 0, "ShowUnauthorized changed the menu before the status item started")
	noErr(t, c.Start())
	c.ShowUnauthorized()
	if len(native.menus) != 1 {
		require.FailNowf(t, "test failure", "menus sent = %d, want 1", len(native.menus))
	}
	got := native.menus[0]
	want := []struct {
		tag      int
		disabled bool
	}{{menuTagUnauthorizedTitle, true}, {menuTagAuthorize, false}, {menuTagSeparatorUnauthorized, false}, {menuTagQuit, false}}
	require.Lenf(t, got, len(want), "unauthorized menu has %d entries, want %d", len(got), len(want))
	for i, w := range want {
		if got[i].Tag != w.tag || got[i].Disabled != w.disabled {
			require.FailNowf(t, "test failure", "entry %d = tag %d disabled %v, want tag %d disabled %v", i, got[i].Tag, got[i].Disabled, w.tag, w.disabled)
		}
	}
	if got[2].Kind != menuEntrySeparator {
		require.FailNowf(t, "test failure", "entry 2 kind = %v, want a separator", got[2].Kind)
	}
	// A reload while access is missing keeps the unauthorized menu.
	c.Sync(menuTestSettings())
	if len(native.menus) != 1 {
		require.FailNowf(t, "test failure", "Sync replaced the unauthorized menu: %d menus", len(native.menus))
	}
	c.ShowAuthorized()
	if !hasMenuTag(native.menus[len(native.menus)-1], menuTagIgnoreApp) || len(native.menus) != 2 {
		require.FailNowf(t, "test failure", "ShowAuthorized did not send the main menu: %d menus", len(native.menus))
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
	noErr(t, c.Start())
	c.ShowUnauthorized()
	{
		err := c.handle(menuBarClick{Tag: menuTagAuthorize})
		require.NoErrorf(t, err, "Authorize = %v", err)
	}
	require.Equalf(t, 1, opens, "opens = %d, want 1", opens)
	openErr = errors.New("no System Settings")
	{
		err := c.handle(menuBarClick{Tag: menuTagAuthorize})
		require.NoErrorf(t, err, "Authorize with a failing open = %v, want nil", err)
	}
	require.Falsef(t, opens != 2 || len(logged) != 1 || !strings.Contains(logged[0], "no System Settings"), "opens=%d logged=%q", opens, logged)
	// Without a backend the item does nothing.
	c.openAccessibility = nil
	{
		err := c.handle(menuBarClick{Tag: menuTagAuthorize})
		require.NoErrorf(t, err, "Authorize without a backend = %v", err)
	}
}
