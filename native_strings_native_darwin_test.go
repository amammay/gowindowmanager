//go:build darwin && cgo

package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A path that is not valid UTF-8 has no NSString, and fileURLWithPath:nil raises. The
// path is rejected before NSWorkspace is asked, so nothing opens.
func TestOpenFileRejectsInvalidUTF8Path(t *testing.T) {
	for _, path := range []string{"/nonexistent/\xff.json", "/nonexistent/cut\xe7\xaa"} {
		err := openFileWithDefaultApp(path)
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "not valid UTF-8"), "openFileWithDefaultApp(%q) = %v, want a UTF-8 error", path, err)
	}
}

// A window title longer than the stack badge's 256-byte buffer is cut between
// characters, not dropped, so its row shows the title rather than the app name alone.
func TestNativeTitleCopyKeepsLongTitlePrefix(t *testing.T) {
	cjk := strings.Repeat("漢", 100) // 300 bytes
	emoji := strings.Repeat("a", 253) + "😀b"
	for _, tc := range []struct {
		name, text, want string
	}{
		{"short", "Inbox — Mail", "Inbox — Mail"},
		{"ascii exactly full", strings.Repeat("x", 255), strings.Repeat("x", 255)},
		{"ascii too long", strings.Repeat("x", 300), strings.Repeat("x", 255)},
		{"cjk too long", cjk, strings.Repeat("漢", 85)},
		{"emoji at the end", emoji, strings.Repeat("a", 253)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := nativeUTF8PrefixForTest(tc.text, 256)
			if got != tc.want {
				assert.Failf(t, "test failure", "%s: got %d bytes %q, want %d bytes", tc.name, len(got), got[:min(len(got), 24)], len(tc.want))
			}
			assert.Truef(t, utf8.ValidString(got), "%s: invalid UTF-8", tc.name)
		})
	}
}
