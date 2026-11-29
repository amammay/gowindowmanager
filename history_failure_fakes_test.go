package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// ffWindowState is the shared, scriptable model of one real window.
// Each handle the session opens points at the same state, the way two
// AXUIElement references point at one window.
type ffWindowState struct {
	id     string
	frame  Rect
	script []ffApply // consumed one entry per Apply; empty means adopt the requested frame
	gone   error     // when set, every Apply fails with it (window disappeared)
}

type ffApplyKind int

const (
	ffAdopt     ffApplyKind = iota // frame becomes the requested frame, no error
	ffReject                       // frame unchanged, error returned
	ffConstrain                    // frame becomes the step frame (app-enforced), a *constrainedPlacementError is returned
)

type ffApply struct {
	kind  ffApplyKind
	err   error
	frame Rect
}

var (
	errFFReject   = errors.New("ff: AX element rejected the write")
	errFFStale    = errors.New("ff: AX element is no longer valid")
	errFFOpen     = errors.New("ff: could not open focused window")
	errFFDisplays = errors.New("ff: display query failed")
	errFFRestore  = errors.New("ff: restore write rejected")
)

// ffConstrainedMsg is the text the native verification reports for a constrained write.
const ffConstrainedMsg = "window manager constrained placement (AX errors 0/0/0; actual frame differs from requested)"

func (s *ffWindowState) at() Rect { return s.frame }

func ffWin(id string, frame Rect) *ffWindowState { return &ffWindowState{id: id, frame: frame} }

// ffHandle is one historyWindow object. Frame reports the frame captured when
// the handle was opened, as the native focusedWindow does. Close is counted per
// handle so double closes and leaks are visible.
type ffHandle struct {
	state    *ffWindowState
	snapshot Rect
	closes   int
}

func (h *ffHandle) Frame() Rect { return h.snapshot }

func (h *ffHandle) Apply(r Rect) error {
	s := h.state
	if s.gone != nil {
		return s.gone
	}
	step := ffApply{kind: ffAdopt}
	if len(s.script) > 0 {
		step = s.script[0]
		s.script = s.script[1:]
	}
	switch step.kind {
	case ffReject:
		return step.err
	case ffConstrain:
		s.frame = step.frame
		return &constrainedPlacementError{Requested: r, Actual: step.frame, msg: ffConstrainedMsg}
	default:
		s.frame = r
		return nil
	}
}

func (h *ffHandle) Same(other historyWindow) bool {
	o, ok := other.(*ffHandle)
	return ok && o.state.id == h.state.id
}

func (h *ffHandle) Close() { h.closes++ }

type ffBackend struct {
	windows      map[string]*ffWindowState
	order        []string // window id returned by each successive open call
	handles      []*ffHandle
	opens        int
	openErr      error
	displayErr   error
	empty        bool
	displayCalls int
}

func newFFBackend(windows ...*ffWindowState) *ffBackend {
	b := &ffBackend{windows: map[string]*ffWindowState{}}
	for _, w := range windows {
		b.windows[w.id] = w
	}
	return b
}

func (b *ffBackend) queue(ids ...string) { b.order = append(b.order, ids...) }

func (b *ffBackend) open() (historyWindow, error) {
	b.opens++
	if b.openErr != nil {
		return nil, b.openErr
	}
	if len(b.order) == 0 {
		return nil, errors.New("ff: no scripted open left")
	}
	id := b.order[0]
	b.order = b.order[1:]
	s := b.windows[id]
	h := &ffHandle{state: s, snapshot: s.frame}
	b.handles = append(b.handles, h)
	return h, nil
}

func (b *ffBackend) displays() ([]Display, int, error) {
	b.displayCalls++
	if b.displayErr != nil {
		return nil, 0, b.displayErr
	}
	if b.empty {
		return nil, 0, nil
	}
	full := Rect{0, 0, 1200, 800}
	return []Display{{Frame: full, Visible: full}}, 0, nil
}

func ffSession(b *ffBackend, repeat bool, mode SubsequentExecutionMode) *actionSession {
	return &actionSession{open: b.open, displays: b.displays, repeatedMaximizeRestoresPrevious: repeat, subsequentExecutionMode: mode, selectedCycleSizes: defaultCycleSizeBits}
}

func ffSnapshot(s *actionSession) []historyState {
	out := make([]historyState, len(s.states))
	for i, st := range s.states {
		out[i] = *st
	}
	return out
}

func ffAssertStates(t *testing.T, s *actionSession, before []historyState) {
	t.Helper()
	{
		after := ffSnapshot(s)
		require.Equalf(t, after, before, "session state changed by failed call:\nbefore=%+v\nafter =%+v", before, after)
	}
}

// ffAssertCloses checks the exact close count of every handle opened so far, in open order.
func ffAssertCloses(t *testing.T, b *ffBackend, want []int) {
	t.Helper()
	if len(b.handles) != len(want) {
		require.FailNowf(t, "test failure", "opened %d handles, want %d", len(b.handles), len(want))
	}
	for i, h := range b.handles {
		if h.closes != want[i] {
			require.FailNowf(t, "test failure", "handle %d (window %s) closed %d times, want %d", i, h.state.id, h.closes, want[i])
		}
	}
}

// ffRestoreUnavailable asserts the error a restore returns when nothing was tracked.
func ffRestoreUnavailable(t *testing.T, err error) {
	t.Helper()
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "restore unavailable"), "restore err=%v, want restore unavailable", err)
}

type ffStep struct {
	action string
	fail   bool // reject the Apply of this call; the failed call must leave all state untouched
}

func ffWithoutFailures(steps []ffStep) []ffStep {
	var out []ffStep
	for _, st := range steps {
		if !st.fail {
			out = append(out, st)
		}
	}
	return out
}

// ffRunScenario runs steps against one window, injecting a rejected write for
// each fail step and asserting the session state is byte-for-byte unchanged by
// that call. It returns the window frame after every successful call, then after
// a final restore (which must return the original frame).
func ffRunScenario(t *testing.T, mode SubsequentExecutionMode, repeat bool, orig Rect, steps []ffStep) []Rect {
	t.Helper()
	w := ffWin("a", orig)
	b := newFFBackend(w)
	for range len(steps) + 1 { // one open per call, plus the final restore
		b.queue("a")
	}
	s := ffSession(b, repeat, mode)
	var frames []Rect
	for _, st := range steps {
		if st.fail {
			w.script = append(w.script, ffApply{kind: ffReject, err: errFFReject})
			before := ffSnapshot(s)
			frameBefore := w.frame
			wantErrIs(t, s.Perform(st.action), errFFReject)
			if w.frame != frameBefore {
				require.FailNowf(t, "test failure", "%s: rejected write moved the window to %+v", st.action, w.frame)
			}
			ffAssertStates(t, s, before)
			continue
		}
		{
			err := s.Perform(st.action)
			require.NoErrorf(t, err, "%s: %v", st.action, err)
		}
		frames = append(frames, w.frame)
	}
	{
		err := s.Perform("restore")
		require.NoErrorf(t, err, "final restore: %v", err)
	}
	frames = append(frames, w.frame)
	wantFrame(t, w, orig, "final restore")
	s.Close()
	return frames
}

func ffCompareFrames(t *testing.T, got, want []Rect) {
	t.Helper()
	require.Equalf(t, want, got, "failed call changed later placements:\ngot =%+v\nwant=%+v", got, want)
}
