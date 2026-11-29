package main

import ()

// Fake windows, displays, and sessions shared across the test files.

type fakeWindowState struct {
	id              string
	frame           Rect
	applyErr        error
	closed          int
	bundleID        string
	bundleAvailable bool
	applyCalls      int
	sameCalls       int
	applied         []Rect
}

func (s *fakeWindowState) at() Rect { return s.frame }

type fakeWindow struct {
	state              *fakeWindowState
	snapshot           Rect
	applicationWindows []historyWindow
	enumerationErr     error
	enumerationCalls   int
	allWindows         []historyWindow
	allWindowsErr      error
	allWindowsCalls    int
	// unfilteredWindows, when non-nil, is what reverse-all enumerates.
	unfilteredWindows []historyWindow
	unfilteredCalls   int
}

func (w *fakeWindow) Frame() Rect { return w.snapshot }

func (w *fakeWindow) AppBundleID() (string, bool) { return w.state.bundleID, w.state.bundleAvailable }

func (w *fakeWindow) ApplicationWindows() ([]historyWindow, error) {
	w.enumerationCalls++
	return w.applicationWindows, w.enumerationErr
}

func (w *fakeWindow) AllWindows() ([]historyWindow, error) {
	w.allWindowsCalls++
	return w.allWindows, w.allWindowsErr
}

func (w *fakeWindow) AllWindowsUnfiltered() ([]historyWindow, error) {
	w.unfilteredCalls++
	if w.unfilteredWindows != nil {
		return w.unfilteredWindows, w.allWindowsErr
	}
	return w.allWindows, w.allWindowsErr
}

func (w *fakeWindow) Apply(r Rect) error {
	w.state.applyCalls++
	w.state.applied = append(w.state.applied, r)
	if w.state.applyErr != nil {
		e := w.state.applyErr
		w.state.applyErr = nil
		return e
	}
	w.state.frame = r
	return nil
}

func (w *fakeWindow) Same(other historyWindow) bool {
	w.state.sameCalls++
	o, ok := other.(*fakeWindow)
	return ok && w.state.id == o.state.id
}

func (w *fakeWindow) Close() { w.state.closed++ }

type fakeHistoryBackend struct {
	states        map[string]*fakeWindowState
	next          []string
	displayList   []Display
	primary       int
	emptyDisplays bool
	displayCalls  int
}

func (b *fakeHistoryBackend) open() (historyWindow, error) {
	id := b.next[0]
	b.next = b.next[1:]
	s := b.states[id]
	return &fakeWindow{state: s, snapshot: s.frame}, nil
}

func (b *fakeHistoryBackend) displays() ([]Display, int, error) {
	b.displayCalls++
	if b.emptyDisplays {
		return nil, 0, nil
	}
	if b.displayList != nil {
		return b.displayList, b.primary, nil
	}
	return []Display{{Visible: Rect{0, 0, 100, 100}}}, 0, nil
}

func newFakeSession(b *fakeHistoryBackend, repeat bool) *actionSession {
	return &actionSession{open: b.open, displays: b.displays, repeatedMaximizeRestoresPrevious: repeat, subsequentExecutionMode: SubsequentNone, selectedCycleSizes: defaultCycleSizeBits}
}

func fakeState(id string, frame Rect) *fakeWindowState { return &fakeWindowState{id: id, frame: frame} }

var singleDisplay = []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
