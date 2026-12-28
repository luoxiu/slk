package emoji

import "testing"

// TestCodeMapParity sanity-checks that the iamcal-derived glyph table
// matches the glyphs slk previously got from kyokomi/emoji for a spread
// of emoji shapes (simple, VS16, keycap, ZWJ family, flag).
func TestCodeMapParity(t *testing.T) {
	want := map[string]string{
		":+1:":                 "👍",
		":heart:":              "❤️",
		":one:":                "1️⃣",
		":flag-fi:":            "🇫🇮",
		":man-woman-girl-boy:": "👨‍👩‍👧‍👦",
	}
	cm := CodeMap()
	for code, glyph := range want {
		if cm[code] != glyph {
			t.Errorf("CodeMap()[%q] = %q, want %q", code, cm[code], glyph)
		}
	}
}
