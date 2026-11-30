package main

import (
	"math"
	"testing"

	"github.com/amammay/gowindowmanager/internal/coop"
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/winanim"
)

// animAXState is the Accessibility state of a fake window, shared by the window handles the
// test hands out, as one window has one state.
type animAXState struct {
	frame          Rect
	positionWrites int
	sizeWrites     int
	rejectSize     bool
	minimumWidth   float64
	releases       int
}

// animFakeRaw is a fake winanim.WindowRaw over an animAXState. It records release.
type animFakeRaw struct {
	st       *animAXState
	released bool
}

func (r *animFakeRaw) ApplyAchieved(target geometry.Rect) (geometry.Rect, error) {
	r.WritePosition(winanim.Point{X: target.X, Y: target.Y})
	r.WriteSize(winanim.Size{Width: target.Width, Height: target.Height})
	return geometry.Rect(r.st.frame), nil
}

func (r *animFakeRaw) Position() (winanim.Point, winanim.AXResult) {
	if r.released {
		return winanim.Point{}, winanim.AXCannotComplete
	}
	return winanim.Point{X: r.st.frame.X, Y: r.st.frame.Y}, winanim.AXSuccess
}
func (r *animFakeRaw) Size() (winanim.Size, winanim.AXResult) {
	if r.released {
		return winanim.Size{}, winanim.AXCannotComplete
	}
	return winanim.Size{Width: r.st.frame.Width, Height: r.st.frame.Height}, winanim.AXSuccess
}
func (r *animFakeRaw) Geometry() (geometry.Rect, winanim.AXResult) {
	if r.released {
		return geometry.Rect{}, winanim.AXCannotComplete
	}
	return geometry.Rect(r.st.frame), winanim.AXSuccess
}
func (r *animFakeRaw) WritePosition(p winanim.Point) winanim.AXResult {
	if r.released {
		return winanim.AXCannotComplete
	}
	r.st.frame.X, r.st.frame.Y = p.X, p.Y
	r.st.positionWrites++
	return winanim.AXSuccess
}
func (r *animFakeRaw) WriteSize(s winanim.Size) winanim.AXResult {
	if r.released {
		return winanim.AXCannotComplete
	}
	r.st.sizeWrites++
	if r.st.rejectSize {
		return winanim.AXFailure
	}
	r.st.frame.Width, r.st.frame.Height = max(s.Width, r.st.minimumWidth), s.Height
	return winanim.AXSuccess
}
func (r *animFakeRaw) FullScreen() (bool, bool)          { return false, true }
func (r *animFakeRaw) MinimumSize() (winanim.Size, bool) { return winanim.Size{}, false }
func (r *animFakeRaw) BeginAdjustment() func()           { return func() {} }
func (r *animFakeRaw) Release() {
	if !r.released {
		r.released = true
		r.st.releases++
	}
}

// animTestWindow is a window the animator and the session can drive. Frame is the frame read
// when the window was opened, as a focused-window handle caches it.
type animTestWindow struct {
	id         uint32
	pid        int
	bundle     string
	ax         *animAXState
	snapshot   Rect
	fixedSize  bool
	applyCalls int
	closed     int
}

func (w *animTestWindow) Frame() Rect                 { return w.snapshot }
func (w *animTestWindow) AppBundleID() (string, bool) { return w.bundle, w.bundle != "" }
func (w *animTestWindow) ProcessIdentifier() int      { return w.pid }
func (w *animTestWindow) WindowID() (uint32, bool)    { return w.id, w.id != 0 }
func (w *animTestWindow) AnimationRaw() winanim.WindowRaw {
	return &animFakeRaw{st: w.ax}
}
func (w *animTestWindow) traits() coop.WindowTraits {
	return coop.WindowTraits{Resizable: !w.fixedSize}
}
func (w *animTestWindow) WindowTraits() windowTraits {
	return windowTraits{resizable: !w.fixedSize}
}
func (w *animTestWindow) Apply(r Rect) error {
	w.applyCalls++
	w.ax.frame = r
	w.snapshot = r
	return nil
}
func (w *animTestWindow) Same(other historyWindow) bool {
	o, ok := other.(*animTestWindow)
	return ok && o.id == w.id
}
func (w *animTestWindow) Close() { w.closed++ }

// animClock is a manual clock for the animator.
type animClock struct{ now float64 }

func (c *animClock) read() float64 { return c.now }

// animRig is an animator over one fake window, with its clock and window server.
type animRig struct {
	ax      *animAXState
	clock   *animClock
	enabled bool
	// displays and serverUnread feed the animator; nil and false are the defaults.
	displays       func() []geometry.Rect
	serverUnread   bool
	missionControl func() bool
	animator       *winanim.Animator
}

func newAnimRig(frame Rect, enabled bool) *animRig {
	r := &animRig{ax: &animAXState{frame: frame}, clock: &animClock{}, enabled: enabled}
	r.animator = winanim.NewAnimator(winanim.AnimatorOptions{
		Enabled:              func() bool { return r.enabled },
		MissionControlActive: func() bool { return r.missionControl != nil && r.missionControl() },
		Clock:                r.clock.read,
		DisplayFrames: func() []geometry.Rect {
			if r.displays == nil {
				return nil
			}
			return r.displays()
		},
		ServerFrame: func(uint32) (geometry.Rect, bool) {
			if r.serverUnread {
				return geometry.Rect{}, false
			}
			return geometry.Rect(r.ax.frame), true
		},
	})
	return r
}

// window returns a window over the rig's AX state, opened now.
func (r *animRig) window(id uint32) *animTestWindow {
	return &animTestWindow{id: id, pid: 4242, bundle: "com.example.app", ax: r.ax, snapshot: r.ax.frame}
}

// tick advances the clock one frame and polls the animator, as the listener loop does.
func (r *animRig) tick() {
	r.clock.now += 1.0 / 60
	r.animator.Poll()
}

// settle ticks until the animator is idle, and fails after too many frames.
func (r *animRig) settle(t *testing.T) {
	t.Helper()
	for i := 0; i < 3000; i++ {
		if !r.animator.Busy() {
			return
		}
		r.tick()
	}
	t.Fatalf("animation did not finish; frame=%+v", r.ax.frame)
}

// animSameRect is true when two frames agree within a point on each edge, as the animation
// tests compare frames the window server rounds.
func animSameRect(a, b Rect) bool {
	return math.Abs(a.X-b.X) <= 1 && math.Abs(a.Y-b.Y) <= 1 && math.Abs(a.Width-b.Width) <= 1 && math.Abs(a.Height-b.Height) <= 1
}

// logicalFrame is the animator's logical frame of w, in the package's Rect.
func logicalFrame(a *winanim.Animator, w winanim.Window) (Rect, bool) {
	frame, ok := a.LogicalFrame(w)
	return Rect(frame), ok
}
