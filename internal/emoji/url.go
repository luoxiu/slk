package emoji

// vs16 is U+FE0F, the variation selector that requests emoji
// presentation for a base codepoint. Slack's CDN PRESERVES VS16 in
// URL paths (e.g., :heart: at U+2764 U+FE0F serves as
// "2764-fe0f.png", not "2764.png"). The earlier design doc
// hypothesized VS16 was stripped; empirical fetching against the CDN
// (a 403 for "2764.png" vs a 200 for "2764-fe0f.png") disproved
// that. ZWJ (U+200D) sequences and regional-indicator flag pairs
// are also preserved verbatim.
//
// The constant is retained because tokens.go uses it for scanning
// raw emoji-presentation sequences in message text.
const vs16 = '\uFE0F'

// SlackSkinToneNumber is the inverse of slackSkinTone: Slack's number
// (2-6) for a skin tone modifier codepoint.
func SlackSkinToneNumber(modifier rune) (int, bool) {
	if modifier < lightestSkinTone || modifier > lightestSkinTone+4 {
		return 0, false
	}
	return int(modifier-lightestSkinTone) + 2, true
}

// lightestSkinTone is U+1F3FB, the lightest skin tone modifier; the
// other four follow it in order.
const lightestSkinTone rune = 0x1F3FB
