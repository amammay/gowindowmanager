package main

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// trustRig is a menu rig whose menu follows a faked trust state, wired as listen
// wires it: the monitor is attached before the Sync that starts the listener loop.
type trustRig struct {
	*menuRig
	trusted bool
	monitor *accessibilityMonitor
	clock   time.Time
}

func newTrustRig(t *testing.T, trusted bool, settings SettingsSnapshot) *trustRig {
	t.Helper()
	r := &trustRig{menuRig: newMenuRig(t, false, settings), trusted: trusted, clock: time.Unix(0, 0)}
	r.monitor = &accessibilityMonitor{
		trusted:  func() bool { return r.trusted },
		now:      func() time.Time { return r.clock },
		interval: accessibilityPollInterval,
		logf:     func(string, ...any) {},
	}
	r.c.watchTrust(r.monitor)
	r.c.Sync(settings)
	return r
}

// setTrust changes the trust state and lets the monitor sample it.
func (r *trustRig) setTrust(trusted bool) {
	r.trusted = trusted
	r.clock = r.clock.Add(accessibilityPollInterval)
	r.monitor.Poll()
}

// wantMenu checks the menu last sent to the item.
func (r *trustRig) wantMenu(t *testing.T, unauthorized bool) {
	t.Helper()
	require.True(t, (len(r.native.menus)) != (0), "no menu was sent")
	want := menuBarEntries(r.c.settings)
	if unauthorized {
		want = unauthorizedMenuEntries()
	}
	{
		got := r.native.menus[len(r.native.menus)-1]
		require.Truef(t, slices.Equal(got, want), "unauthorized=%v: last menu is %+v", unauthorized, got)
	}
}

// With hideMenubarIcon on at start, an item that a reload adds later still follows
// Accessibility trust.
func TestMenuBarAddedByReloadFollowsTrust(t *testing.T) {
	r := newTrustRig(t, true, hiddenMenuSettings())
	r.c.Sync(menuTestSettings())
	r.wantMenu(t, false)
	r.setTrust(false)
	r.wantMenu(t, true)
	r.setTrust(true)
	r.wantMenu(t, false)
}

func TestMenuBarAddedWhileAccessIsMissingShowsUnauthorizedMenu(t *testing.T) {
	for name, startTrusted := range map[string]bool{"revoked while hidden": true, "missing at start": false} {
		t.Run(name, func(t *testing.T) {
			r := newTrustRig(t, startTrusted, hiddenMenuSettings())
			r.setTrust(false)
			require.Equal(t, 0, r.native.starts, "a trust change added the hidden item")
			r.c.Sync(menuTestSettings())
			r.wantMenu(t, true)
			// A later reload keeps it.
			r.c.Sync(menuTestSettings())
			r.wantMenu(t, true)
			r.setTrust(true)
			r.wantMenu(t, false)
		})
	}
}

func TestMenuBarOpenedWhileHiddenAndUnauthorized(t *testing.T) {
	r := newTrustRig(t, true, hiddenMenuSettings())
	r.setTrust(false)
	noErr(t, r.c.OpenMenu())
	r.wantMenu(t, true)
}

func TestRegainedTrustDoesNotAddRemovedItem(t *testing.T) {
	r := newTrustRig(t, true, menuTestSettings())
	r.native.removed = true
	noErr(t, r.c.Poll())
	r.setTrust(false)
	r.setTrust(true)
	if r.c.started || r.native.starts != 1 {
		require.FailNowf(t, "test failure", "the removed item came back: started=%v starts=%d", r.c.started, r.native.starts)
	}
}
