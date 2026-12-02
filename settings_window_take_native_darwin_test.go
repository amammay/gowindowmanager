//go:build darwin && cgo

package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A queued change reaches Go whole, however long its value. The import and
// export buttons queue the chosen file's path, which can be far longer than the
// window's other values (PATH_MAX is 1024 bytes), and a cut path would write the
// export somewhere else. No window is opened: the queue is filled directly.
func TestSettingsWindowTakeKeepsLongValues(t *testing.T) {
	native := newSettingsWindowNative()
	for _, ok := true, true; ok; _, ok = native.Take() {
	}
	path := "/Users/someone/" + strings.Repeat("folder-é/", 60) + "RectangleConfig.json"
	id := settingsIDExportRectangleConfig + strings.Repeat("x", 200)
	settingsWindowQueueForTest(id, path)
	settingsWindowQueueForTest(settingsIDGapSize, "5")
	got, ok := native.Take()
	if !ok || got.ID != id || got.Value != path {
		t.Fatalf("Take = %v, %q (%d bytes) %q (%d bytes), want the %d-byte id and %d-byte path", ok, got.ID, len(got.ID), got.Value, len(got.Value), len(id), len(path))
	}
	got, ok = native.Take()
	if !ok || got.ID != settingsIDGapSize || got.Value != "5" {
		t.Fatalf("second Take = %v, %+v", ok, got)
	}
	{
		_, ok := native.Take()
		require.False(t, ok, "the queue holds a change it was not given")
	}
}
