package main

import (
	"slices"
	"time"
)

// Todo display-change reflow (upstream issue #764, TodoDisplayChangeReflow).
//
// Upstream observes NSApplication's screen-parameter notifications and, once a
// burst has been quiet for a settle delay, runs the Todo reflow without bringing
// the Todo window forward. This port has no notification loop, so the listener's
// poll samples the display layout instead, at most once per sampleInterval, and
// treats a sample that differs from the previous one as a notification.
//
// Unlike upstream, a display that is unplugged and plugged back in between two
// samples, ending with an identical layout, is not seen. Upstream's layoutChanged
// covers that case only when its notification handler observed the intermediate
// layout too. Polling cannot observe notifications at all, so this is the
// closest equivalent.
//
// The layout is sampled whether or not Todo mode is on, so lastLayout tracks the
// screens as upstream does. Turning Todo mode on therefore never reflows from a
// layout that was recorded while it was off.

const (
	// todoDisplaySampleInterval is how often the display layout is sampled.
	todoDisplaySampleInterval = 250 * time.Millisecond
	// todoDisplaySettleDelay is how long the layout must stay unchanged before the
	// reflow, as upstream's settleDelay.
	todoDisplaySettleDelay = time.Second
)

// todoDisplayBounds is one display's frame and visible frame, raw from displays(),
// before screen-edge gaps.
type todoDisplayBounds struct {
	Frame, Visible Rect
}

// todoDisplayLayout is the ordered list of every display's bounds. Equality is
// exact and ordered, as upstream's ScreenLayout.
type todoDisplayLayout []todoDisplayBounds

// todoDisplayReflow polls the display layout and reflows Todo mode once it settles.
type todoDisplayReflow struct {
	session        *actionSession
	displays       func() ([]Display, int, error)
	now            func() time.Time
	sampleInterval time.Duration
	settleDelay    time.Duration
	logf           func(format string, args ...any)

	// primed is set once a layout has been read. Until then no sample is compared,
	// so a displays() error at construction does not reflow when it recovers.
	primed bool
	// lastLayout is the layout at the last reflow, or at the start.
	lastLayout todoDisplayLayout
	// lastSample is the layout of the most recent sample.
	lastSample todoDisplayLayout
	sampledAt  time.Time
	// changing is set while a notification's settle timer runs, and lastChange is
	// the time of the latest notification.
	changing   bool
	lastChange time.Time
	// layoutChanged is set when a notification saw a layout other than lastLayout,
	// and stays set until the next reflow.
	layoutChanged bool
	// loggedErrs holds each displays() error message already logged.
	loggedErrs map[string]bool
}

// newTodoDisplayReflow returns a controller that samples the layout from now. It
// reads the layout once, so lastLayout starts at the layout in effect now.
func newTodoDisplayReflow(session *actionSession, displays func() ([]Display, int, error), now func() time.Time, logf func(format string, args ...any)) *todoDisplayReflow {
	r := &todoDisplayReflow{
		session:        session,
		displays:       displays,
		now:            now,
		sampleInterval: todoDisplaySampleInterval,
		settleDelay:    todoDisplaySettleDelay,
		logf:           logf,
		loggedErrs:     map[string]bool{},
	}
	r.sample(now())
	return r
}

// Poll samples the layout when a sample is due and settles a pending change once
// it has been quiet for the settle delay. It is called from the listener loop.
func (r *todoDisplayReflow) Poll() {
	now := r.now()
	if now.Sub(r.sampledAt) >= r.sampleInterval {
		r.sample(now)
	}
	if r.changing && now.Sub(r.lastChange) >= r.settleDelay {
		r.changing = false
		r.settle()
	}
}

// sample reads the layout and records a notification when it differs from the
// previous sample. A failed read is ignored, and the next sample is taken after
// the usual interval.
func (r *todoDisplayReflow) sample(now time.Time) {
	r.sampledAt = now
	layout, ok := r.readLayout()
	if !ok {
		return
	}
	if !r.primed {
		r.primed = true
		r.lastLayout = layout
		r.lastSample = layout
		return
	}
	if !slices.Equal(layout, r.lastSample) {
		if !slices.Equal(layout, r.lastLayout) {
			r.layoutChanged = true
		}
		r.changing = true
		r.lastChange = now
	}
	r.lastSample = layout
}

// settle runs the reflow for a settled change. As upstream, lastLayout is
// recorded before the reflow, and the reflow runs only when Todo mode is on. A
// reflow error is logged and does not stop the controller.
func (r *todoDisplayReflow) settle() {
	if !r.layoutChanged && slices.Equal(r.lastSample, r.lastLayout) {
		return
	}
	r.layoutChanged = false
	r.lastLayout = r.lastSample
	s := r.session
	if !s.todoEnabled || !s.todoModeOn || s.todoApplication == "" {
		return
	}
	if err := s.reflowTodo(false); err != nil {
		r.log("todo reflow after display change: %v", err)
	}
}

// readLayout returns the current layout. A failure is logged once per distinct
// message, and an empty display list is treated as a failure.
func (r *todoDisplayReflow) readLayout() (todoDisplayLayout, bool) {
	displays, _, err := r.displays()
	if err != nil {
		if msg := err.Error(); !r.loggedErrs[msg] {
			r.loggedErrs[msg] = true
			r.log("reading displays for todo reflow: %v", err)
		}
		return nil, false
	}
	if len(displays) == 0 {
		return nil, false
	}
	layout := make(todoDisplayLayout, 0, len(displays))
	for _, d := range displays {
		layout = append(layout, todoDisplayBounds{Frame: d.Frame, Visible: d.Visible})
	}
	return layout, true
}

func (r *todoDisplayReflow) log(format string, args ...any) {
	if r.logf != nil {
		r.logf(format, args...)
	}
}
