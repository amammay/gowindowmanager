package main

// Names in settings, shortcuts and URLs ignore case for ASCII letters only. The
// Unicode mappings of strings.ToLower, ToUpper and EqualFold also turn look-alike
// letters (ſ, ı, İ) into ASCII ones, which would accept a misspelled name.

// asciiLower lowers the ASCII letters of s and leaves every other byte alone.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// asciiUpper raises the ASCII letters of s and leaves every other byte alone.
func asciiUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'a' <= c && c <= 'z' {
			b[i] = c - ('a' - 'A')
		}
	}
	return string(b)
}
