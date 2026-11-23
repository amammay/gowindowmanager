package main

// resolveWindowID ports AccessibilityElement.getWindowId. A real ID wins. Otherwise,
// when the window has a process ID and a frame, the first on-screen record of that
// process whose frame equals the window's frame exactly supplies the ID; list is
// called only for this step. Otherwise a non-null frame yields a derived stand-in
// from the element's hash. Otherwise there is no ID.
func resolveWindowID(realID uint32, hasReal bool, pid int, frame Rect, hasFrame bool, list func() []spaceWindowRecord, elementHash uint64, hasHash bool) (uint32, bool) {
	if hasReal {
		return realID, true
	}
	if pid > 0 && hasFrame && list != nil {
		// Take the first match, as upstream does: the list is front to back.
		for _, record := range list() {
			if record.pid == pid && record.frame == frame {
				return record.id, true
			}
		}
	}
	if hasFrame && !frame.isNull() && hasHash {
		return derivedWindowID(elementHash), true
	}
	return 0, false
}

// derivedWindowID is upstream's deriveWindowId: the high bit keeps derived IDs out of
// the real window ID space, and the low 31 bits come from the element's hash.
func derivedWindowID(hash uint64) uint32 {
	return 0x80000000 | (uint32(hash) & 0x7fffffff)
}

// isDerivedWindowID reports whether id is a stand-in from derivedWindowID rather than
// a real CGWindowID.
func isDerivedWindowID(id uint32) bool {
	return id&0x80000000 != 0
}

// windowIDInput is one window of a batch to resolve. ID is the real CGWindowID, 0
// when the native read failed.
type windowIDInput struct {
	ID      uint32
	PID     int
	Frame   Rect
	Hash    uint64
	HasHash bool
}

// resolveWindowIDs resolves a batch of windows with resolveWindowID. The on-screen
// list is read at most once for the whole batch, and not at all when every window
// already has a real ID. An unresolved window yields 0.
func resolveWindowIDs(inputs []windowIDInput, list func() []spaceWindowRecord) []uint32 {
	var records []spaceWindowRecord
	loaded := false
	shared := func() []spaceWindowRecord {
		if !loaded {
			loaded = true
			if list != nil {
				records = list()
			}
		}
		return records
	}
	out := make([]uint32, len(inputs))
	for i, in := range inputs {
		id, ok := resolveWindowID(in.ID, in.ID != 0, in.PID, in.Frame, true, shared, in.Hash, in.HasHash)
		if ok {
			out[i] = id
		}
	}
	return out
}
