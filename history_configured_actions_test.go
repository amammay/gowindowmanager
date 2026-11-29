package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// frameStep is one press and the frame it must leave. A non-zero movedTo moves
// the window externally before the press.
type frameStep struct {
	action  string
	want    Rect
	movedTo Rect
}

// frameCase drives one fresh window through a configured session.
type frameCase struct {
	name      string
	start     Rect
	displays  []Display
	repeat    bool // repeated maximize restores the previous frame
	configure func(*actionSession)
	steps     []frameStep
}

func runFrameCases(t *testing.T, cases []frameCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := fakeState("a", tc.start)
			s := newFakeSession(windowBackend(w, len(tc.steps), tc.displays), tc.repeat)
			t.Cleanup(s.Close)
			if tc.configure != nil {
				tc.configure(s)
			}
			for i, step := range tc.steps {
				if step.movedTo != (Rect{}) {
					w.frame = step.movedTo
				}
				mustPerform(t, s, step.action)
				if w.frame != step.want {
					require.FailNowf(t, "test failure", "step %d %s: frame = %+v; want %+v", i, step.action, w.frame, step.want)
				}
			}
		})
	}
}

// pressed is the steps of repeating one action once per wanted frame.
func pressed(action string, want ...Rect) []frameStep {
	out := make([]frameStep, len(want))
	for i, frame := range want {
		out[i] = frameStep{action: action, want: frame}
	}
	return out
}

var (
	insetDisplay      = []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}}
	twoEqualDisplays  = screens(Rect{0, 0, 1000, 800}, Rect{1000, 0, 1000, 800})
	portraitDisplay   = screens(Rect{0, 0, 800, 1000})
	cycleMonitorSetup = func(s *actionSession) { s.subsequentExecutionMode = SubsequentCycleMonitor }
)

func minimumSize(width, height float64) func(*actionSession) {
	return func(s *actionSession) {
		s.minimumWindowWidth, s.minimumWindowHeight, s.minimumWindowConfigured = width, height, true
	}
}

func TestConfiguredSizeActions(t *testing.T) {
	small := Rect{10, 10, 20, 20}
	mid := Rect{500, 300, 600, 400}
	wide := Rect{200, 200, 600, 300}
	runFrameCases(t, []frameCase{
		{name: "specified uses configured size and restores", start: small, displays: insetDisplay,
			configure: func(s *actionSession) { s.specifiedWidth, s.specifiedHeight = 1200, 800 },
			steps:     []frameStep{{action: "specified", want: Rect{360, 152, 1200, 800}}, {action: "restore", want: small}}},
		{name: "specified zero session uses defaults", start: small, displays: insetDisplay,
			steps: pressed("specified", Rect{120, 27, 1680, 1050})},
		{name: "specified is not cycled by monitor mode", start: small, displays: twoEqualDisplays,
			configure: func(s *actionSession) {
				s.subsequentExecutionMode = SubsequentCycleMonitor
				s.specifiedWidth, s.specifiedHeight = 500, .5
			},
			steps: pressed("specified", Rect{250, 200, 500, 400}, Rect{250, 200, 500, 400})},
		{name: "almost maximize uses configured fractions and restores", start: small, displays: insetDisplay,
			configure: func(s *actionSession) { s.almostMaximizeWidth, s.almostMaximizeHeight = .5, .6 },
			steps:     []frameStep{{action: "almost-maximize", want: Rect{480, 236, 960, 633}}, {action: "restore", want: small}}},
		{name: "almost maximize zero session uses defaults", start: small, displays: insetDisplay,
			steps: pressed("almost-maximize", Rect{96, 77, 1728, 950})},
		{name: "almost maximize configured fractions follow cycle monitor", start: small, displays: twoEqualDisplays,
			configure: func(s *actionSession) {
				s.subsequentExecutionMode = SubsequentCycleMonitor
				s.almostMaximizeWidth, s.almostMaximizeHeight = .5, .5
			},
			steps: pressed("almost-maximize", Rect{250, 200, 500, 400}, Rect{1250, 200, 500, 400})},
		{name: "almost maximize repeat restores with configured fractions", start: small, displays: singleDisplay, repeat: true,
			configure: func(s *actionSession) { s.almostMaximizeWidth, s.almostMaximizeHeight = .5, .5 },
			steps:     pressed("almost-maximize", Rect{250, 200, 500, 400}, small)},

		{name: "resize uses configured steps and restores", start: mid, displays: insetDisplay,
			configure: func(s *actionSession) { s.sizeOffset, s.widthStepSize = 50, 10 },
			steps: []frameStep{
				{action: "larger", want: Rect{475, 275, 650, 450}},
				{action: "larger-width", want: Rect{470, 275, 660, 450}},
				{action: "restore", want: mid},
			}},
		{name: "resize zero session uses default steps", start: mid, displays: insetDisplay,
			steps: []frameStep{{action: "larger", want: Rect{485, 285, 630, 430}}, {action: "smaller-width", want: Rect{500, 285, 600, 430}}}},
		{name: "resize non-positive size offset uses default", start: mid, displays: insetDisplay,
			configure: func(s *actionSession) { s.sizeOffset = -5 },
			steps:     pressed("larger", Rect{485, 285, 630, 430})},
		{name: "resize configured steps stay on display in cycle monitor", start: Rect{300, 200, 400, 300}, displays: twoEqualDisplays,
			configure: func(s *actionSession) {
				s.subsequentExecutionMode = SubsequentCycleMonitor
				s.sizeOffset = 50
			},
			steps: pressed("larger", Rect{275, 175, 450, 350}, Rect{250, 150, 500, 400})},

		{name: "shrink uses configured minimum fractions", start: Rect{300, 200, 400, 300}, displays: singleDisplay,
			configure: minimumSize(.375, .25),
			steps:     []frameStep{{action: "smaller", want: Rect{300, 200, 400, 300}}, {action: "smaller-height", want: Rect{300, 215, 400, 270}}}},
		{name: "shrink zero session keeps window at default minimum", start: Rect{300, 200, 270, 300}, displays: singleDisplay,
			steps: pressed("smaller", Rect{300, 200, 270, 300})},
		{name: "shrink zero session shrinks above default minimum", start: Rect{300, 200, 400, 300}, displays: singleDisplay,
			steps: pressed("smaller", Rect{315, 215, 370, 270})},
		{name: "shrink configured zero minimum allows tiny window", start: Rect{100, 100, 40, 40}, displays: singleDisplay,
			configure: minimumSize(0, 0),
			steps:     pressed("smaller", Rect{115, 115, 10, 10})},
		{name: "shrink out of range minimum shrinks above default", start: Rect{300, 200, 400, 300}, displays: singleDisplay,
			configure: minimumSize(1.5, -1),
			steps:     pressed("smaller", Rect{315, 215, 370, 270})},
		{name: "shrink out of range minimum keeps window at default", start: Rect{300, 200, 270, 300}, displays: singleDisplay,
			configure: minimumSize(1.5, -1),
			steps:     pressed("smaller", Rect{300, 200, 270, 300})},

		{name: "halve width stops at configured minimum", start: wide, displays: singleDisplay,
			configure: minimumSize(.375, .25),
			steps:     pressed("halve-width-left", wide)},
		{name: "halve height above configured minimum", start: wide, displays: singleDisplay,
			configure: minimumSize(.25, .125),
			steps:     pressed("halve-height-up", Rect{200, 200, 600, 150})},
		{name: "halve configured minimum follows cycle monitor", start: wide, displays: twoEqualDisplays,
			configure: func(s *actionSession) {
				s.subsequentExecutionMode = SubsequentCycleMonitor
				minimumSize(.125, .25)(s)
			},
			steps: pressed("halve-width-left", Rect{200, 200, 300, 300}, Rect{1000, 200, 150, 300})},
		{name: "halve default minimum stops cycle monitor", start: wide, displays: twoEqualDisplays,
			configure: cycleMonitorSetup,
			steps:     pressed("halve-width-left", Rect{200, 200, 300, 300}, Rect{200, 200, 300, 300})},
		{name: "halve ignores configured steps", start: wide, displays: singleDisplay,
			configure: func(s *actionSession) { s.sizeOffset, s.widthStepSize = 50, 10 },
			steps:     pressed("halve-width-left", Rect{200, 200, 300, 300})},

		{name: "smaller shrinks maximized height with flag", start: Rect{0, 0, 500, 800}, displays: singleDisplay,
			configure: func(s *actionSession) { s.smallerShrinksMaximizedHeight = true },
			steps:     pressed("smaller", Rect{0, 15, 470, 770})},
		{name: "smaller keeps maximized height without flag", start: Rect{0, 0, 500, 800}, displays: singleDisplay,
			steps: pressed("smaller", Rect{0, 0, 470, 800})},
		{name: "smaller with curtain disabled", start: Rect{500, 100, 500, 400}, displays: singleDisplay,
			configure: func(s *actionSession) { s.disableResizeCurtain = true },
			steps:     pressed("smaller", Rect{515, 115, 470, 370})},
		{name: "smaller zero-config applies curtain", start: Rect{500, 100, 500, 400}, displays: singleDisplay,
			steps: pressed("smaller", Rect{530, 115, 470, 370})},
	})
}

func TestDirectionalMoveSettings(t *testing.T) {
	start := Rect{120, 100, 400, 300}
	resize := func(s *actionSession) { s.resizeOnDirectionalMove = true }
	uncentered := func(s *actionSession) { s.uncenteredDirectionalMove = true }
	left := func(x, width float64) Rect { return Rect{x, 250, width, 300} }
	runFrameCases(t, []frameCase{
		{name: "left cycles 1/2 2/3 1/3", start: start, displays: singleDisplay, configure: resize,
			steps: pressed("move-left", left(0, 500), left(0, 666), left(0, 333), left(0, 500))},
		{name: "right twice", start: start, displays: singleDisplay, configure: resize,
			steps: pressed("move-right", left(500, 500), left(334, 666))},
		{name: "up twice", start: start, displays: singleDisplay, configure: resize,
			steps: pressed("move-up", Rect{300, 0, 400, 400}, Rect{300, 0, 400, 533})},
		{name: "down twice", start: start, displays: singleDisplay, configure: resize,
			steps: pressed("move-down", Rect{300, 400, 400, 400}, Rect{300, 267, 400, 533})},
		{name: "changing action restarts cycle", start: start, displays: singleDisplay, configure: resize,
			steps: append(pressed("move-left", left(0, 500), left(0, 666)), frameStep{action: "move-right", want: left(500, 500)})},
		{name: "external move restarts cycle", start: start, displays: singleDisplay, configure: resize,
			steps: append(pressed("move-left", left(0, 500), left(0, 666)),
				frameStep{action: "move-left", movedTo: left(50, 666), want: left(0, 500)})},
		{name: "uncentered resize", start: start, displays: singleDisplay,
			configure: func(s *actionSession) { resize(s); uncentered(s) },
			steps:     pressed("move-left", Rect{0, 100, 500, 300})},
		{name: "resize setting off", start: start, displays: singleDisplay,
			steps: pressed("move-left", left(0, 400), left(0, 400))},
		{name: "cycle monitor keeps precedence", start: start, displays: twoEqualDisplays,
			configure: func(s *actionSession) { resize(s); cycleMonitorSetup(s) },
			steps:     pressed("move-left", left(0, 500), left(1000, 500))},
		{name: "uncentered move left", start: start, displays: singleDisplay, configure: uncentered,
			steps: pressed("move-left", Rect{0, 100, 400, 300})},
		{name: "zero-config move left centers", start: start, displays: singleDisplay,
			steps: pressed("move-left", left(0, 400))},
		{name: "uncentered move down", start: start, displays: singleDisplay, configure: uncentered,
			steps: pressed("move-down", Rect{120, 500, 400, 300})},
	})
}

func TestCenterHalfCycles(t *testing.T) {
	start := Rect{120, 100, 400, 300}
	cycles := func(s *actionSession) { s.centerHalfCycles = true }
	column := func(x, width float64) Rect { return Rect{x, 0, width, 800} }
	half, twoThirds := column(250, 500), column(167, 667)
	cases := []frameCase{
		{name: "cycles 1/2 2/3 1/3", start: start, displays: singleDisplay, configure: cycles,
			steps: pressed("center-half", half, twoThirds, column(334, 333), half)},
		{name: "portrait display cycles height", start: start, displays: portraitDisplay, configure: cycles,
			steps: pressed("center-half", Rect{0, 250, 800, 500}, Rect{0, 166, 800, 667}, Rect{0, 333, 800, 333})},
		{name: "changing action restarts cycle", start: start, displays: singleDisplay, configure: cycles,
			steps: append(pressed("center-half", half, twoThirds),
				frameStep{action: "left-half", want: column(0, 500)}, frameStep{action: "center-half", want: half})},
		{name: "external move restarts cycle", start: start, displays: singleDisplay, configure: cycles,
			steps: append(pressed("center-half", half, twoThirds),
				frameStep{action: "center-half", movedTo: column(200, 667), want: half})},
		{name: "setting off", start: start, displays: singleDisplay,
			steps: pressed("center-half", half, half)},
		{name: "cycle monitor keeps precedence", start: start, displays: twoEqualDisplays,
			configure: func(s *actionSession) { cycles(s); cycleMonitorSetup(s) },
			steps:     pressed("center-half", half, column(1250, 500))},
	}
	for _, mode := range append([]SubsequentExecutionMode{SubsequentNone}, nonNoneModes...) {
		cases = append(cases, frameCase{name: "cycles on one display in mode " + string(mode), start: start, displays: singleDisplay,
			configure: func(s *actionSession) { cycles(s); s.subsequentExecutionMode = mode },
			steps:     pressed("center-half", half, twoThirds)})
	}
	runFrameCases(t, cases)
}

func TestCenterHalfCycleRestartsAfterDisplayTransfer(t *testing.T) {
	a := fakeState("a", Rect{120, 100, 400, 300})
	primary := Display{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}
	external := Display{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}}
	backend := windowBackend(a, 5, []Display{primary})
	s := newFakeSession(backend, false)
	s.centerHalfCycles = true
	s.subsequentExecutionMode = SubsequentCycleMonitor
	defer s.Close()

	press := func(want Rect) {
		t.Helper()
		mustPerform(t, s, "center-half")
		wantFrame(t, a, want, "center-half")
	}
	half := Rect{250, 0, 500, 800}
	twoThirds := Rect{167, 0, 667, 800}
	press(half)
	press(twoThirds)

	backend.displayList = []Display{primary, external}
	press(Rect{1250, 0, 500, 800})
	press(half)

	backend.displayList = []Display{primary}
	press(twoThirds)
}
