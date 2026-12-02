package stackbadge

import (
	"testing"

	"github.com/amammay/gowindowmanager/internal/textutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelectionTable(t *testing.T) {
	tests := []struct {
		name                  string
		current, delta, count int
		want                  int
		ok                    bool
	}{
		{"up from the first row stays", 0, -1, 3, 0, true},
		{"down from the first row", 0, 1, 3, 1, true},
		{"down from the last row stays", 2, 1, 3, 2, true},
		{"down from the middle row", 1, 1, 3, 2, true},
		{"large step up clamps to the first row", 2, -5, 3, 0, true},
		{"no step in a single row", 1, 0, 1, 0, true},
		{"down in an empty list", 0, 1, 0, 0, false},
		{"up in an empty list", 0, -1, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Selection(tt.current, tt.delta, tt.count)
			if got != tt.want || ok != tt.ok {
				t.Errorf("Selection(%d, %d, %d) = %d, %v; want %d, %v", tt.current, tt.delta, tt.count, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestNavigationKeyTable(t *testing.T) {
	const (
		shift    = 1 << 17
		control  = 1 << 18
		option   = 1 << 19
		command  = 1 << 20
		function = 1 << 23
		numPad   = 1 << 21
	)
	tests := []struct {
		name      string
		key       int
		modifiers uint64
		want      Key
		ok        bool
	}{
		{"up", 0x7E, 0, KeyUp, true},
		{"down", 0x7D, 0, KeyDown, true},
		{"return", 0x24, 0, KeyCommit, true},
		{"keypad enter", 0x4C, 0, KeyCommit, true},
		{"escape", 0x35, 0, KeyEscape, true},
		{"up with function flag", 0x7E, function | numPad, KeyUp, true},
		{"shift up", 0x7E, shift, 0, false},
		{"option return", 0x24, option, 0, false},
		{"command escape", 0x35, command, 0, false},
		{"control down", 0x7D, control, 0, false},
		{"letter a", 0x00, 0, 0, false},
		{"caps lock is not a modifier", 0x24, 1 << 16, KeyCommit, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NavigationKey(tt.key, tt.modifiers)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("NavigationKey(%#x, %#x) = %d, %v; want %d, %v", tt.key, tt.modifiers, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestDisplayTitleTable(t *testing.T) {
	tests := []struct {
		owner, title, want string
	}{
		{"Editor", "Editor - notes.md", "notes.md"},
		{"Editor", "Editor — notes.md", "notes.md"},
		{"Editor", "Editor: notes.md", "notes.md"},
		{"Editor", "Notes", "Notes"},
		{"Editor", "", "Editor"},
		{"", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			got := DisplayTitle(tt.owner, tt.title)
			assert.Equalf(t, tt.want, got, "DisplayTitle(%q, %q) = %q; want %q", tt.owner, tt.title, got, tt.want)
		})
	}
}

// The titles differ only in digit runs or are identical, so Foundation and
// textutil.NaturalCompare order them the same way.
func TestRowsOrderNumericallyThenByID(t *testing.T) {
	stacked := []Window{
		{ID: 1, PID: 1, Frame: Rect{}},
		{ID: 3, PID: 3, Frame: Rect{}},
		{ID: 2, PID: 2, Frame: Rect{}},
	}
	titles := map[WindowID]string{1: "Window 10", 3: "Window 2", 2: "Window 2"}
	rows := Rows(stacked, func(w Window) (string, string) { return titles[w.ID], "" }, textutil.NaturalCompare)
	want := []WindowID{2, 3, 1}
	require.Len(t, rows, len(want))
	for i, row := range rows {
		assert.Equalf(t, want[i], row.ID, "row %d = %+v; want window %d (order %v)", i, row, want[i], rows)
	}
}
