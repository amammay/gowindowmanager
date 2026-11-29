//go:build darwin && cgo

package main

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestNativeAllWindowsEnumeration is a read-only check of the native all-window
// enumeration against the live desktop. It logs each window's process identifier and
// frame, closes every returned window, and never writes a frame. It runs only when
// GOWINDOWMANAGER_NATIVE_ENUM=1 is set.
func TestNativeAllWindowsEnumeration(t *testing.T) {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_ENUM") != "1" {
		t.Skip("set GOWINDOWMANAGER_NATIVE_ENUM=1 to enumerate the windows of every application on screen")
	}
	windows, err := (&focusedWindow{}).AllWindows()
	require.NoErrorf(t, err, "AllWindows: %v", err)
	t.Logf("AllWindows returned %d windows", len(windows))
	for _, window := range windows {
		fw, ok := window.(*focusedWindow)
		if !ok {
			window.Close()
			require.FailNowf(t, "test failure", "AllWindows returned %T; want *focusedWindow", window)
		}
		t.Logf("processID %d frame %+v", fw.ProcessIdentifier(), fw.Frame())
		fw.Close()
	}
}
