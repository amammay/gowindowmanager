package textutil

import (
	"strings"
	"unicode/utf8"
)

// UTF8Prefix returns the longest valid UTF-8 prefix of at most limit bytes that ends
// between characters, with any invalid bytes dropped. Text copied into a fixed C
// buffer is cut with it: the native side cannot convert a split character.
func UTF8Prefix(value string, limit int) string {
	value = strings.ToValidUTF8(value, "")
	if len(value) <= limit {
		return value
	}
	end := max(limit, 0)
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end]
}
