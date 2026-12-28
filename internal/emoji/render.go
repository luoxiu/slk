package emoji

import (
	"regexp"
	"strings"
)

// shortcodeRe matches Slack-style emoji shortcodes embedded in text:
// a colon, a name made of letters/digits/_/+/-, then a closing colon.
// Anchored by the colons; non-greedy isn't needed because the inner
// class disallows colons. Matches what Slack permits in custom emoji
// names plus the kyokomi built-in set.
var shortcodeRe = regexp.MustCompile(`:[A-Za-z0-9_+\-]+:`)

// ResolveShortcodesInText substitutes safe Slack-style :shortcode:
// sequences in s with their Unicode characters, each followed by a space.
// Shortcodes ShouldRenderUnicode refuses stay the literal :name:. Unknown shortcodes pass through unchanged.
func ResolveShortcodesInText(s string) string {
	return shortcodeRe.ReplaceAllStringFunc(s, func(match string) string {
		glyph, ok := ShortcodeGlyph(strings.Trim(match, ":"))
		if !ok {
			// Unrecognized shortcode; pass through.
			return match
		}
		resolved := glyph + " "
		if ShouldRenderUnicode(resolved) {
			return resolved
		}
		return match
	})
}
