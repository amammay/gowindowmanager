package main

import (
	"context"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requireDeadline(t *testing.T, label string, want time.Duration, got time.Duration, ok bool) {
	t.Helper()
	require.Truef(t, ok, "%s: no deadline, want %v", label, want)
	require.Equalf(t, want, got, "%s: deadline", label)
}

func requireNoDeadline(t *testing.T, label string, got time.Duration, ok bool) {
	t.Helper()
	require.Falsef(t, ok, "%s: deadline %v, want none", label, got)
}

func TestEarliestWakeTakesTheNearestDeadline(t *testing.T) {
	none := func() (time.Duration, bool) { return 0, false }
	at := func(d time.Duration) func() (time.Duration, bool) {
		return func() (time.Duration, bool) { return d, true }
	}
	got, ok := earliestWake()()
	requireNoDeadline(t, "no sources", got, ok)
	got, ok = earliestWake(none, nil, none)()
	requireNoDeadline(t, "idle sources", got, ok)
	got, ok = earliestWake(none, at(time.Second), nil, at(40*time.Millisecond), at(200*time.Millisecond))()
	requireDeadline(t, "mixed sources", 40*time.Millisecond, got, ok)
	got, ok = earliestWake(at(0), at(time.Second))()
	requireDeadline(t, "a due source", 0, got, ok)
}

func TestControllerDeadlines(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	now := base
	clock := func() time.Time { return now }

	t.Run("frontmost application fallback read", func(t *testing.T) {
		tracker := &frontAppTracker{now: clock, nextRead: base.Add(700 * time.Millisecond)}
		got, ok := tracker.NextDeadline()
		requireDeadline(t, "before the read", 700*time.Millisecond, got, ok)
		now = base.Add(2 * time.Second)
		got, ok = tracker.NextDeadline()
		requireDeadline(t, "overdue read", 0, got, ok)
		now = base
	})

	t.Run("trust monitor", func(t *testing.T) {
		monitor := &accessibilityMonitor{now: clock}
		got, ok := monitor.NextDeadline()
		requireDeadline(t, "first sample", 0, got, ok)
		monitor.known, monitor.next = true, base.Add(300*time.Millisecond)
		got, ok = monitor.NextDeadline()
		requireDeadline(t, "next sample", 300*time.Millisecond, got, ok)
	})

	t.Run("enhanced UI activation", func(t *testing.T) {
		mode := enhancedUIDisableEnable
		count := uint64(0)
		c := &enhancedUIActivation{mode: func() enhancedUIMode { return mode }, now: clock, activations: func() uint64 { return count }}
		got, ok := c.NextDeadline()
		requireNoDeadline(t, "mode never disables Enhanced UI", got, ok)
		mode = enhancedUIFrontmostDisable
		got, ok = c.NextDeadline()
		requireDeadline(t, "not primed", hotkeyPollInterval, got, ok)
		c.primed, c.readUntil = true, base.Add(enhancedUIActivationReads)
		got, ok = c.NextDeadline()
		requireDeadline(t, "reading after an activation", hotkeyPollInterval, got, ok)
		c.pending = &enhancedUIPendingWrite{due: base.Add(enhancedUIActivationDelay)}
		got, ok = c.NextDeadline()
		requireDeadline(t, "pending write while reading", enhancedUIActivationDelay, got, ok)
		now = base.Add(time.Second)
		c.pending = nil
		got, ok = c.NextDeadline()
		requireNoDeadline(t, "reads over, nothing pending", got, ok)
		c.pending = &enhancedUIPendingWrite{due: base.Add(time.Second + 30*time.Millisecond)}
		got, ok = c.NextDeadline()
		requireDeadline(t, "pending write", 30*time.Millisecond, got, ok)
		now = base
	})

	t.Run("todo display reflow", func(t *testing.T) {
		session := newActionSession(listenerConfig{})
		r := newTodoDisplayReflow(session, nil, clock, nil)
		got, ok := r.NextDeadline()
		requireNoDeadline(t, "Todo off", got, ok)
		session.todoEnabled, session.todoModeOn, session.todoApplication = true, true, "com.example.todo"
		got, ok = r.NextDeadline()
		requireDeadline(t, "first sample", 0, got, ok)
		r.sampledAt = base.Add(-100 * time.Millisecond)
		got, ok = r.NextDeadline()
		requireDeadline(t, "next sample", todoDisplaySampleInterval-100*time.Millisecond, got, ok)
		r.changing, r.lastChange = true, base.Add(-todoDisplaySettleDelay+50*time.Millisecond)
		got, ok = r.NextDeadline()
		requireDeadline(t, "settle before the sample", 50*time.Millisecond, got, ok)
	})

	t.Run("polling-pace controllers", func(t *testing.T) {
		got, ok := (&stackBadgeController{}).NextDeadline()
		requireNoDeadline(t, "badge off", got, ok)
		got, ok = (&stackBadgeController{enabled: true}).NextDeadline()
		requireDeadline(t, "badge on", hotkeyPollInterval, got, ok)

		got, ok = (&newWindowController{}).NextDeadline()
		requireNoDeadline(t, "new-window action off", got, ok)
		got, ok = (&newWindowController{started: true}).NextDeadline()
		requireDeadline(t, "new-window action on", hotkeyPollInterval, got, ok)

		snap := &snapDragController{started: true, machine: &snapDragMachine{}}
		got, ok = snap.NextDeadline()
		requireNoDeadline(t, "no released restore", got, ok)
		snap.machine.releasedRestore = &snapDragReleasedRestore{}
		got, ok = snap.NextDeadline()
		requireDeadline(t, "released restore", hotkeyPollInterval, got, ok)

		got, ok = (&mouseButtonController{started: true, shortcuts: []Shortcut{{Key: "mouse4"}}}).NextDeadline()
		requireNoDeadline(t, "bound buttons", got, ok)
		got, ok = (&mouseButtonController{started: true}).NextDeadline()
		requireDeadline(t, "tap kept for a held button", hotkeyPollInterval, got, ok)
	})
}

func TestForwardSignalsWithWakeKeepsOrderAndWakes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := make(chan os.Signal, 2)
	var wakes atomic.Int32
	out := forwardSignalsWithWake(ctx, in, func() { wakes.Add(1) })
	in <- syscall.SIGHUP
	in <- syscall.SIGUSR1
	for _, want := range []os.Signal{syscall.SIGHUP, syscall.SIGUSR1} {
		select {
		case got := <-out:
			assert.Equal(t, want, got)
		case <-time.After(time.Second):
			require.FailNow(t, "signal was not forwarded")
		}
	}
	close(in)
	select {
	case _, ok := <-out:
		assert.False(t, ok, "the forwarded channel must close when the input closes")
	case <-time.After(time.Second):
		require.FailNow(t, "the forwarded channel did not close")
	}
	assert.Equal(t, int32(3), wakes.Load(), "one wake per signal and one for the close")
}

func TestRunListenerWakesTheSourceWhenItsContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	woken := make(chan struct{})
	source := &blockingSource{woken: woken}
	done := make(chan error, 1)
	go func() {
		done <- runListener(ctx, source, listenerLoop{action: func(Shortcut) error { return nil }, report: func(error) {}, wake: func() {
			select {
			case woken <- struct{}{}:
			default:
			}
		}})
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		require.FailNow(t, "the listener did not stop after its context ended")
	}
}

// blockingSource waits the full timeout unless the loop's wake fires, as the native
// pump does.
type blockingSource struct{ woken chan struct{} }

func (*blockingSource) Start() error { return nil }
func (*blockingSource) Stop() error  { return nil }
func (s *blockingSource) Next(timeout time.Duration) (Shortcut, error) {
	select {
	case <-s.woken:
	case <-time.After(timeout):
	}
	return Shortcut{}, nil
}
