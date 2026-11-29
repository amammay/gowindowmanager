package main

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeDisplayClock is the injected clock. Tests advance it themselves.
type fakeDisplayClock struct{ t time.Time }

func (c *fakeDisplayClock) now() time.Time { return c.t }

// fakeDisplaySource is the injected displays function. It counts its calls.
type fakeDisplaySource struct {
	layout []Display
	err    error
	calls  int
}

func (f *fakeDisplaySource) read() ([]Display, int, error) {
	f.calls++
	if f.err != nil {
		return nil, 0, f.err
	}
	return append([]Display(nil), f.layout...), 0, nil
}

var (
	todoLayoutB = []Display{{Frame: Rect{0, 0, 1200, 800}, Visible: Rect{0, 0, 1200, 800}}}
	todoLayoutC = []Display{{Frame: Rect{0, 0, 1200, 800}, Visible: Rect{0, 20, 1200, 780}}}
)

const todoDisplayTick = 100 * time.Millisecond

// todoDisplayTestRig is a Todo session whose display layout is fakeDisplaySource.
// The Todo window sits on the single display of todoOneDisplay.
type todoDisplayTestRig struct {
	rig    *todoTestRig
	clock  *fakeDisplayClock
	src    *fakeDisplaySource
	reflow *todoDisplayReflow
	logs   []string
}

func newTodoDisplayTestRig(settings SettingsSnapshot) *todoDisplayTestRig {
	todo := newTodoTestWindow("todo", Rect{600, 0, 400, 800})
	rig := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	d := &todoDisplayTestRig{
		rig:   rig,
		clock: &fakeDisplayClock{t: time.Unix(1000, 0)},
		src:   &fakeDisplaySource{layout: todoOneDisplay},
	}
	rig.s.displays = d.src.read
	d.reflow = newTodoDisplayReflow(rig.s, d.src.read, d.clock.now, func(format string, args ...any) {
		d.logs = append(d.logs, fmt.Sprintf(format, args...))
	})
	return d
}

// step advances the clock by n polling ticks, polling after each.
func (d *todoDisplayTestRig) step(n int) {
	for range n {
		d.clock.t = d.clock.t.Add(todoDisplayTick)
		d.reflow.Poll()
	}
}

// stepUntilChanging polls until a notification starts the settle timer.
func (d *todoDisplayTestRig) stepUntilChanging(t *testing.T) {
	t.Helper()
	for range 20 {
		if d.reflow.changing {
			return
		}
		d.step(1)
	}
	require.FailNow(t, "no notification was sampled")
}

// reflows returns the Todo reflows run so far. Each reflow lists the Todo
// application's windows once, and nothing else in these tests does.
func (d *todoDisplayTestRig) reflows() int { return d.rig.native.listCalls }

func TestTodoDisplayReflowNoChangeNoReflow(t *testing.T) {
	d := newTodoDisplayTestRig(todoTestSettings())
	d.step(100)
	if d.reflows() != 0 {
		require.FailNowf(t, "test failure", "reflowed %d times without a layout change", d.reflows())
	}
}

func TestTodoDisplayReflowSingleChangeReflowsOnceAfterSettle(t *testing.T) {
	d := newTodoDisplayTestRig(todoTestSettings())
	d.src.layout = todoLayoutB
	d.stepUntilChanging(t)
	changedAt := d.reflow.lastChange

	d.step(8) // 800 ms after the notification
	require.Truef(t, (d.reflows()) == (0), "reflowed before the settle delay")
	d.step(2) // 1000 ms after the notification
	{
		got := d.clock.t.Sub(changedAt)
		require.Equalf(t, time.Duration(todoDisplaySettleDelay), got, "test stepping is off: %v after the notification", got)
	}
	if d.reflows() != 1 {
		require.FailNowf(t, "test failure", "reflows = %d after the settle delay; want 1", d.reflows())
	}
	d.step(50)
	if d.reflows() != 1 {
		require.FailNowf(t, "test failure", "reflows = %d after more quiet time; want 1", d.reflows())
	}
	{
		brings := d.rig.todo.brings
		assert.Equalf(t, 0, brings, "reflow brought the Todo window to front %d times; want 0 (bringToFront=false)", brings)
	}
	assert.True(t, (len(d.rig.todo.state.applied)) != (0), "reflow did not place the Todo window")
	if !slicesEqualDisplayLayout(d.reflow.lastLayout, todoLayoutB) {
		assert.Failf(t, "test failure", "lastLayout = %v; want the new layout", d.reflow.lastLayout)
	}
}

func TestTodoDisplayReflowBurstReflowsOnceAfterLastChange(t *testing.T) {
	d := newTodoDisplayTestRig(todoTestSettings())
	// Changes every 300 ms, each seen by a sample, so the settle timer keeps
	// restarting for the whole burst.
	for i := range 10 {
		if i%2 == 0 {
			d.src.layout = todoLayoutB
		} else {
			d.src.layout = todoLayoutC
		}
		d.step(3)
		require.Truef(t, (d.reflows()) == (0), "reflowed during a burst after %d changes", i+1)
	}
	// Back to the original layout: still a change, seen by a sample.
	d.src.layout = todoOneDisplay
	d.step(3)
	lastChange := d.reflow.lastChange
	d.step(8)
	require.Truef(t, (d.reflows()) == (0), "reflowed before the settle delay after the burst")
	d.step(2)
	if d.reflows() != 1 {
		require.FailNowf(t, "test failure", "reflows = %d after the burst settled; want 1", d.reflows())
	}
	{
		got := d.clock.t.Sub(lastChange)
		require.Equalf(t, time.Duration(todoDisplaySettleDelay), got, "settled %v after the last notification; want %v", got, todoDisplaySettleDelay)
	}
	d.step(50)
	if d.reflows() != 1 {
		require.FailNowf(t, "test failure", "reflows = %d after more quiet time; want 1", d.reflows())
	}
}

func TestTodoDisplayReflowRevertBeforeSettleStillReflows(t *testing.T) {
	d := newTodoDisplayTestRig(todoTestSettings())
	d.src.layout = todoLayoutB
	d.stepUntilChanging(t)
	first := d.reflow.lastChange

	d.src.layout = todoOneDisplay
	for range 20 {
		d.step(1)
		if d.reflow.lastChange != first {
			break
		}
	}
	require.True(t, (d.reflow.lastChange) != (first), "the reverting change was not sampled")
	require.True(t, d.reflow.layoutChanged, "layoutChanged is clear after a change that was seen")
	require.True(t, slices.Equal(d.reflow.lastSample, d.reflow.lastLayout), "test expects the latest sample to match the original layout")
	d.step(10)
	if d.reflows() != 1 {
		require.FailNowf(t, "test failure", "reflows = %d after a change that reverted; want 1", d.reflows())
	}
}

// While Todo is inactive the poll reads no display at all, and turning it back on
// records the layout in effect, so only a later change reflows.
func TestTodoDisplayReflowTodoInactiveReadsNoDisplay(t *testing.T) {
	cases := map[string]func(s *actionSession, on bool){
		"todo off":     func(s *actionSession, on bool) { s.todoEnabled = on },
		"todoMode off": func(s *actionSession, on bool) { s.todoModeOn = on },
		"no todo app": func(s *actionSession, on bool) {
			s.todoApplication = ""
			if on {
				s.todoApplication = todoTestSettings().TodoApplication
			}
		},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			d := newTodoDisplayTestRig(todoTestSettings())
			set(d.rig.s, false)
			before := d.src.calls
			d.src.layout = todoLayoutB
			d.step(100)
			{
				got := d.src.calls - before
				require.Equalf(t, 0, got, "displays() called %d times in 10 s with Todo inactive; want 0", got)
			}
			if d.reflows() != 0 {
				require.FailNowf(t, "test failure", "reflowed %d times with Todo inactive", d.reflows())
			}
			set(d.rig.s, true)
			d.step(50)
			if d.reflows() != 0 {
				require.FailNowf(t, "test failure", "turning Todo back on reflowed %d times for a change made while it was off", d.reflows())
			}
			if !slicesEqualDisplayLayout(d.reflow.lastLayout, todoLayoutB) {
				require.FailNowf(t, "test failure", "lastLayout = %v; want the layout in effect when Todo came on", d.reflow.lastLayout)
			}
			d.src.layout = todoLayoutC
			d.stepUntilChanging(t)
			d.step(15)
			if d.reflows() != 1 {
				require.FailNowf(t, "test failure", "reflows = %d after a change with Todo on; want 1", d.reflows())
			}
		})
	}
}

// A change in progress when Todo turns off is dropped.
func TestTodoDisplayReflowTurningTodoOffDropsAPendingChange(t *testing.T) {
	d := newTodoDisplayTestRig(todoTestSettings())
	d.src.layout = todoLayoutB
	d.stepUntilChanging(t)
	d.rig.s.todoModeOn = false
	d.step(15)
	d.rig.s.todoModeOn = true
	d.step(50)
	if d.reflows() != 0 {
		require.FailNowf(t, "test failure", "reflowed %d times for a change Todo was off for at its settle", d.reflows())
	}
}

func TestTodoDisplayReflowTurningTodoOnDoesNotReflowFromStaleLayout(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoMode = false
	d := newTodoDisplayTestRig(settings)
	if d.src.calls != 0 {
		require.FailNowf(t, "test failure", "construction with Todo mode off read the displays %d times", d.src.calls)
	}
	d.src.layout = todoLayoutB
	d.step(50)
	d.rig.s.todoModeOn = true
	d.step(50)
	if d.reflows() != 0 {
		require.FailNowf(t, "test failure", "turning Todo mode on reflowed %d times from a stale layout", d.reflows())
	}
}

func TestTodoDisplayReflowDisplaysErrorNoReflowLogsOncePerMessage(t *testing.T) {
	d := newTodoDisplayTestRig(todoTestSettings())
	d.src.err = errors.New("no screens")
	d.src.layout = todoLayoutB
	d.step(50)
	d.src.err = errors.New("other failure")
	d.step(50)
	d.src.err = errors.New("no screens")
	d.step(50)
	if d.reflows() != 0 {
		require.FailNowf(t, "test failure", "reflowed %d times while displays failed", d.reflows())
	}
	if len(d.logs) != 2 {
		require.FailNowf(t, "test failure", "logged %d times for two distinct messages; want 2: %v", len(d.logs), d.logs)
	}
	// Recovery sees the new layout as a change against the layout last recorded.
	d.src.err = nil
	d.stepUntilChanging(t)
	d.step(15)
	if d.reflows() != 1 {
		require.FailNowf(t, "test failure", "reflows = %d after recovery; want 1", d.reflows())
	}
}

func TestTodoDisplayReflowPrimesAfterConstructionError(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{600, 0, 400, 800})
	rig := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	src := &fakeDisplaySource{err: errors.New("not yet")}
	rig.s.displays = src.read
	clock := &fakeDisplayClock{t: time.Unix(1000, 0)}
	r := newTodoDisplayReflow(rig.s, src.read, clock.now, nil)
	src.err = nil
	src.layout = todoLayoutB
	for range 30 {
		clock.t = clock.t.Add(todoDisplayTick)
		r.Poll()
	}
	if rig.native.listCalls != 0 {
		require.FailNowf(t, "test failure", "reflowed %d times on the first successful read", rig.native.listCalls)
	}
}

func TestTodoDisplayReflowSampleIntervalRespected(t *testing.T) {
	d := newTodoDisplayTestRig(todoTestSettings())
	before := d.src.calls
	// 10 ms polls for one second: samples at 250, 500, 750 and 1000 ms.
	for range 100 {
		d.clock.t = d.clock.t.Add(10 * time.Millisecond)
		d.reflow.Poll()
	}
	{
		got := d.src.calls - before
		require.Equalf(t, 4, got, "displays() called %d times in 1 s of polls; want 4 at a 250 ms interval", got)
	}
}

func slicesEqualDisplayLayout(got todoDisplayLayout, want []Display) bool {
	if len(got) != len(want) {
		return false
	}
	for i, d := range want {
		if got[i].Frame != d.Frame || got[i].Visible != d.Visible {
			return false
		}
	}
	return true
}
