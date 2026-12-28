package emoji

import "strings"

// ShouldRenderUnicode reports whether an emoji is written out as its
// Unicode character in plain text: only when it is a single codepoint.
// A sequence (base+VS16 such as `❤️`, ZWJ, flags, skin tones) stays the
// :shortcode:, which reads the same everywhere.
//
// Trailing whitespace is ignored. An empty string returns false.
func ShouldRenderUnicode(s string) bool {
	return len([]rune(strings.TrimRight(s, " \t"))) == 1
}
