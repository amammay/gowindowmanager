//go:build darwin && cgo

package main

import (
	"strings"
	"testing"
)

// A path that is not valid UTF-8 has no NSString, and fileURLWithPath:nil raises. The
// path is rejected before NSWorkspace is asked, so nothing opens.
func TestOpenFileRejectsInvalidUTF8Path(t *testing.T) {
	for _, path := range []string{"/nonexistent/\xff.json", "/nonexistent/cut\xe7\xaa"} {
		err := openFileWithDefaultApp(path)
		if err == nil || !strings.Contains(err.Error(), "not valid UTF-8") {
			t.Fatalf("openFileWithDefaultApp(%q) = %v, want a UTF-8 error", path, err)
		}
	}
}
