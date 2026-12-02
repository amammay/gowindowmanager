package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type fakeAppActivation struct {
	startErr      error
	starts, stops int
	pending       []appIdentity
	onStart       func()
}

func (f *fakeAppActivation) Start() error {
	f.starts++
	if f.onStart != nil {
		f.onStart()
	}
	return f.startErr
}

func (f *fakeAppActivation) Stop() { f.stops++ }

// Take keeps only the latest activation, as the native observer does.
func (f *fakeAppActivation) Take() (appIdentity, bool) {
	if len(f.pending) == 0 {
		return appIdentity{}, false
	}
	last := f.pending[len(f.pending)-1]
	f.pending = nil
	return last, true
}

func (f *fakeAppActivation) activate(bundleID string) {
	f.pending = append(f.pending, appIdentity{bundleID: bundleID, available: bundleID != ""})
}

type activationRig struct {
	tracker *frontAppTracker
	native  *fakeAppActivation
	front   *toggleFrontmost
	reads   int
	now     time.Time
	logs    []string
}

// newActivationRig starts a tracker whose focused-application read answers the
// allowed application until a test changes it.
func newActivationRig(startErr error) *activationRig {
	rig := &activationRig{
		native: &fakeAppActivation{startErr: startErr},
		front:  &toggleFrontmost{bundleID: toggleAllowedApp, available: true},
		now:    time.Unix(1000, 0),
	}
	rig.tracker = &frontAppTracker{
		native: rig.native,
		read:   func() (string, bool) { rig.reads++; return rig.front.get() },
		now:    func() time.Time { return rig.now },
		logf:   func(format string, args ...any) { rig.logs = append(rig.logs, format) },
	}
	rig.tracker.Start()
	return rig
}

func (rig *activationRig) requireCurrent(t *testing.T, bundleID string) {
	t.Helper()
	got, available := rig.tracker.Current()
	if got != bundleID || available != (bundleID != "") {
		t.Fatalf("Current = %q, %v, want %q", got, available, bundleID)
	}
}

// later advances the clock past the next fallback read and polls.
func (rig *activationRig) later() {
	rig.now = rig.now.Add(rig.tracker.readInterval)
	rig.tracker.Poll()
}

func TestFrontAppTrackerStartObservesThenReads(t *testing.T) {
	rig := &activationRig{native: &fakeAppActivation{}}
	var order []string
	rig.native.onStart = func() { order = append(order, "observe") }
	rig.tracker = &frontAppTracker{native: rig.native, read: func() (string, bool) {
		order = append(order, "read")
		return toggleDisabledApp, true
	}}
	rig.tracker.Start()
	require.Equalf(t, []string{"observe", "read"}, order, "start order = %v", order)
	rig.requireCurrent(t, toggleDisabledApp)
	rig.tracker.Stop()
	if rig.native.stops != 1 {
		t.Fatalf("stops = %d", rig.native.stops)
	}
}

func TestFrontAppTrackerAppliesActivationsWithoutReading(t *testing.T) {
	rig := newActivationRig(nil)
	reads := rig.reads

	rig.native.activate(toggleDisabledApp)
	rig.tracker.Poll()
	rig.requireCurrent(t, toggleDisabledApp)

	// Only the latest of several activations between two passes counts.
	rig.native.activate(toggleAllowedApp)
	rig.native.activate(toggleOtherDisabled)
	rig.tracker.Poll()
	rig.requireCurrent(t, toggleOtherDisabled)

	// An application without a bundle identifier replaces the earlier one.
	rig.native.activate("")
	rig.tracker.Poll()
	rig.requireCurrent(t, "")

	if rig.reads != reads {
		t.Fatalf("activations within the fallback interval made %d reads", rig.reads-reads)
	}
}

func TestFrontAppTrackerReadsOnlyOncePerInterval(t *testing.T) {
	rig := newActivationRig(nil)
	reads := rig.reads
	for range 9 {
		rig.now = rig.now.Add(rig.tracker.readInterval / 10)
		rig.tracker.Poll()
	}
	if rig.reads != reads {
		t.Fatalf("read %d times before the interval passed", rig.reads-reads)
	}
	rig.now = rig.now.Add(rig.tracker.readInterval / 10)
	rig.tracker.Poll()
	rig.tracker.Poll()
	if rig.reads != reads+1 {
		t.Fatalf("reads after one interval = %d, want 1", rig.reads-reads)
	}
}

func TestFrontAppTrackerFallbackFindsAMissedActivation(t *testing.T) {
	rig := newActivationRig(nil)
	rig.front.bundleID = toggleDisabledApp
	rig.tracker.Poll()
	rig.requireCurrent(t, toggleAllowedApp)
	rig.later()
	rig.requireCurrent(t, toggleDisabledApp)
	rig.front.available = false
	rig.later()
	rig.requireCurrent(t, "")
}

// An unchanged read that disagrees with the last activation, as for an activated
// application without a window, must not undo it.
func TestFrontAppTrackerUnchangedReadKeepsTheActivation(t *testing.T) {
	rig := newActivationRig(nil)
	rig.native.activate(toggleDisabledApp)
	rig.tracker.Poll()
	for range 3 {
		rig.later()
		rig.requireCurrent(t, toggleDisabledApp)
	}
}

func TestFrontAppTrackerActivationWinsOverAReadInTheSamePass(t *testing.T) {
	rig := newActivationRig(nil)
	rig.front.bundleID = toggleOtherDisabled
	rig.native.activate(toggleDisabledApp)
	rig.later()
	rig.requireCurrent(t, toggleDisabledApp)
	rig.later()
	rig.requireCurrent(t, toggleDisabledApp)
}

func TestFrontAppTrackerWithoutObserverFollowsReads(t *testing.T) {
	rig := newActivationRig(errors.New("no observer"))
	if len(rig.logs) != 1 || !strings.Contains(rig.logs[0], "unavailable") {
		t.Fatalf("logs = %q", rig.logs)
	}
	rig.front.bundleID = toggleDisabledApp
	rig.later()
	rig.requireCurrent(t, toggleDisabledApp)
}

func TestActivationSuspendsAndResumesShortcuts(t *testing.T) {
	todo, _ := newToggleRig(t, true, toggleDisabledApp)
	full := fullSetFor(t, todo, true)
	rig := newActivationRig(nil)
	todo.h.frontmost = rig.tracker.Current
	pass := func() {
		t.Helper()
		rig.tracker.Poll()
		noErr(t, todo.h.Poll())
	}

	rig.native.activate(toggleDisabledApp)
	pass()
	require.True(t, todo.h.suspended, "activating a disabled application did not suspend the shortcuts")
	requireOnlyTodoBindings(t, todo.fake.registered)

	// Later passes keep the state although the read still names the old application.
	rig.now = rig.now.Add(appActivationFallbackInterval)
	pass()
	require.True(t, todo.h.suspended, "a fallback read undid the activation")

	rig.native.activate(toggleAllowedApp)
	pass()
	if todo.h.suspended || !reflect.DeepEqual(todo.fake.registered, full) {
		t.Fatalf("activating an allowed application did not resume: %+v", todo.fake.registered)
	}

	// An application without a bundle identifier is never disabled.
	rig.native.activate(toggleDisabledApp)
	pass()
	rig.native.activate("")
	pass()
	require.False(t, todo.h.suspended, "still suspended after an application without an identifier was activated")
}

// A disabledApps change applies to the application already frontmost, with no
// new activation, as upstream's disableApp and enableApp do.
func TestDisabledAppsChangeAppliesToTheTrackedApplication(t *testing.T) {
	todo, _ := newToggleRig(t, true)
	rig := newActivationRig(nil)
	todo.h.frontmost = rig.tracker.Current
	rig.native.activate(toggleDisabledApp)
	rig.tracker.Poll()
	for _, step := range []struct {
		disabled []string
		want     bool
	}{{nil, false}, {[]string{toggleDisabledApp}, true}, {nil, false}} {
		todo.r.s.disabledApps = step.disabled
		noErr(t, todo.h.Poll())
		if todo.h.suspended != step.want {
			t.Fatalf("disabledApps %v: suspended = %v", step.disabled, todo.h.suspended)
		}
	}
}

func TestActivationPausesDragSnapping(t *testing.T) {
	rig := newActivationRig(nil)
	c, s := newSnapTestController(t, &fakeSnapTap{}, singleScreenBackend(), rig.tracker.Current)
	s.disabledApps = []string{toggleDisabledApp}
	c.ignoreDragSnapToo = true
	require.False(t, c.suppressed(), "suppressed for an allowed application")
	rig.native.activate(toggleDisabledApp)
	rig.tracker.Poll()
	require.True(t, c.suppressed(), "activating a disabled application did not pause drag snapping")
	rig.native.activate(toggleAllowedApp)
	rig.tracker.Poll()
	require.False(t, c.suppressed(), "still paused after an allowed application was activated")
}

// Activations grows with every applied activation, the same application again
// included, and with a fallback read that changed the application. A read that
// changes nothing leaves it alone.
func TestFrontAppTrackerCountsActivations(t *testing.T) {
	rig := newActivationRig(nil)
	{
		got := rig.tracker.Activations()
		require.Equalf(t, uint64(0), got, "Activations after Start = %d", got)
	}
	rig.tracker.Poll()
	rig.later()
	{
		got := rig.tracker.Activations()
		require.Equalf(t, uint64(0), got, "Activations after idle passes = %d; want 0", got)
	}
	rig.native.activate(toggleDisabledApp)
	rig.tracker.Poll()
	rig.native.activate(toggleDisabledApp)
	rig.tracker.Poll()
	{
		got := rig.tracker.Activations()
		require.Equalf(t, uint64(2), got, "Activations after two activations = %d; want 2", got)
	}
	rig.front.bundleID = toggleOtherDisabled
	rig.later()
	{
		got := rig.tracker.Activations()
		require.Equalf(t, uint64(3), got, "Activations after a fallback read found a change = %d; want 3", got)
	}
	rig.later()
	{
		got := rig.tracker.Activations()
		require.Equalf(t, uint64(3), got, "Activations after an unchanged read = %d; want 3", got)
	}
}

// With the observer running, the fallback read is only a once-a-minute safety net;
// without it, the reads follow the application every second.
func TestFrontAppTrackerReadIntervalFollowsTheObserver(t *testing.T) {
	rig := newActivationRig(nil)
	require.Equal(t, appActivationSafetyInterval, rig.tracker.readInterval)
	got, ok := rig.tracker.NextDeadline()
	require.True(t, ok)
	require.Equal(t, appActivationSafetyInterval, got)

	failed := &activationRig{native: &fakeAppActivation{startErr: errors.New("no observer")}}
	failed.tracker = &frontAppTracker{native: failed.native, read: func() (string, bool) { return toggleAllowedApp, true }, now: func() time.Time { return failed.now }}
	failed.tracker.Start()
	require.Equal(t, appActivationFallbackInterval, failed.tracker.readInterval)
}
