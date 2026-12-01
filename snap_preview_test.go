package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// previewDisplays is two 1000 by 800 displays side by side, with the menu bar
// and dock unaffected, so visible frames equal the frames.
func previewDisplays() []Display {
	return []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
}

// previewGapSettings turns on screen edge gaps and a window gap.
func previewGapSettings(s *actionSession) {
	s.edgeGaps = screenEdgeGaps{Top: 4, Bottom: 6, Left: 8, Right: 10, TopNotch: -1}
	s.gapSize = 10
}

// committedTarget runs the snap of area on a fresh window at frame and returns
// the frame the window was placed at.
func committedTarget(t *testing.T, displays []Display, frame Rect, area snaparea.Area, configure func(*actionSession)) Rect {
	t.Helper()
	st := &fakeWindowState{id: "w", frame: frame}
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": st}, next: []string{"w"}, displayList: displays}
	s := newFakeSession(backend, false)
	defer s.Close()
	if configure != nil {
		configure(s)
	}
	w, err := backend.open()
	require.NoError(t, err)
	{
		err := s.performSnap(w, area)
		require.NoErrorf(t, err, "performSnap(%s) error: %v", area.Action, err)
	}
	if len(st.applied) != 1 {
		require.FailNowf(t, "test failure", "performSnap(%s) applied %d times, want once", area.Action, len(st.applied))
	}
	return st.applied[0]
}

// previewTarget is snapPreviewRect for the same inputs.
func previewTarget(t *testing.T, displays []Display, frame Rect, area snaparea.Area, configure func(*actionSession)) (Rect, bool) {
	t.Helper()
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{}, displayList: displays}
	s := newFakeSession(backend, false)
	defer s.Close()
	if configure != nil {
		configure(s)
	}
	return s.snapPreviewRect(frame, area, false)
}

// TestSnapPreviewMatchesCommit checks that the preview target equals the frame
// the commit places the window at, for the zone actions of the snap areas, with
// the gaps off and on, on the first and the second display.
func TestSnapPreviewMatchesCommit(t *testing.T) {
	actions := []string{
		"left-half", "right-half", "top-half", "bottom-half",
		"top-left", "top-right", "bottom-left", "bottom-right",
		"maximize", "maximize-height", "almost-maximize", "center",
		"first-third", "center-third", "last-third",
		"first-two-thirds", "last-two-thirds",
		"first-fourth", "last-fourth",
		"top-left-third", "bottom-right-third",
		"top-vertical-third", "middle-vertical-third",
		"top-left-sixth", "bottom-right-sixth",
	}
	cases := []struct {
		name      string
		configure func(*actionSession)
	}{
		{"no gaps", nil},
		{"gaps", previewGapSettings},
	}
	frame := Rect{120, 90, 380, 260}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, screen := range []int{0, 1} {
				for _, action := range actions {
					area := snaparea.Area{Screen: screen, Action: action}
					{
						_, ok := LookupAction(action)
						require.Truef(t, ok, "sample action %s is not in the catalogue", action)
					}
					want := committedTarget(t, previewDisplays(), frame, area, c.configure)
					got, ok := previewTarget(t, previewDisplays(), frame, area, c.configure)
					if !ok {
						assert.Failf(t, "test failure", "%s on display %d (%s): no preview", action, screen, c.name)
						continue
					}
					assert.Equalf(t, want, got, "%s on display %d (%s): preview %+v, committed %+v", action, screen, c.name, got, want)
				}
			}
		})
	}
}

func TestSnapPreviewUsesZoneDisplay(t *testing.T) {
	// The window is on display 0 and the zone is on display 1.
	got, ok := previewTarget(t, previewDisplays(), Rect{100, 100, 300, 300}, snaparea.Area{Screen: 1, Action: "left-half"}, nil)
	require.Falsef(t, !ok || got != (Rect{1000, 0, 500, 800}), "preview = %+v ok %v, want the left half of display 1", got, ok)
}

func TestSnapPreviewIgnoresCursorDisplay(t *testing.T) {
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{}, displayList: previewDisplays()}
	s := newFakeSession(backend, false)
	defer s.Close()
	s.useCursorScreenDetection = true
	s.cursorLocation = func() (float64, float64, bool) { return 1500, 100, true }
	got, ok := s.snapPreviewRect(Rect{100, 100, 300, 300}, snaparea.Area{Screen: 0, Action: "right-half"}, false)
	require.Falsef(t, !ok || got != (Rect{500, 0, 500, 800}), "preview = %+v ok %v, want the right half of display 0", got, ok)
	require.False(t, s.display.cursor.ok, "the preview must restore the cursor display record")
	require.False(t, s.display.forced.ok, "the preview must end with the display override cleared")
}

func TestSnapPreviewTodoStripOnZoneDisplay(t *testing.T) {
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{}, displayList: previewDisplays()}
	s := newFakeSession(backend, false)
	defer s.Close()
	s.todoApplication = "com.example.todo"
	s.todoSidebarWidth = 200
	s.todoWidthUnit = todoWidthPixels
	s.todoSidebarSide = todoSideRight
	got, ok := s.snapPreviewRect(Rect{100, 100, 300, 300}, snaparea.Area{Screen: 1, Action: "right-todo"}, false)
	require.Falsef(t, !ok || got != (Rect{1800, 0, 200, 800}), "preview = %+v ok %v, want the right strip of display 1", got, ok)
	s.todoApplication = ""
	{
		_, ok := s.snapPreviewRect(Rect{}, snaparea.Area{Screen: 1, Action: "right-todo"}, false)
		require.False(t, ok, "a todo preview without a todo application must not be shown")
	}
}

func TestSnapPreviewUnavailableCases(t *testing.T) {
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{}, displayList: previewDisplays()}
	s := newFakeSession(backend, false)
	defer s.Close()
	frame := Rect{100, 100, 300, 300}
	{
		_, ok := s.snapPreviewRect(frame, snaparea.Area{Screen: 0, Action: "no-such-action"}, false)
		require.False(t, ok, "an unknown action must not produce a preview")
	}
	{
		_, ok := s.snapPreviewRect(frame, snaparea.Area{Screen: 3, Action: "left-half"}, false)
		require.False(t, ok, "a zone on a missing display must not produce a preview")
	}
	empty := newFakeSession(&fakeHistoryBackend{states: map[string]*fakeWindowState{}, emptyDisplays: true}, false)
	{
		_, ok := empty.snapPreviewRect(frame, snaparea.Area{Screen: 0, Action: "left-half"}, false)
		require.False(t, ok, "no displays must not produce a preview")
	}
	noDisplays := &actionSession{}
	{
		_, ok := noDisplays.snapPreviewRect(frame, snaparea.Area{Screen: 0, Action: "left-half"}, false)
		require.False(t, ok, "a session without displays must not produce a preview")
	}
}
