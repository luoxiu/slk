package emoji

import (
	"strings"
	"sync"
)

// emojiClusterSet is the set of all grapheme clusters known to
// resolve to standard emoji. Populated from the kyokomi codemap
// values on first lookup. Both the canonical form and a
// VS16-stripped form are inserted so source text using either
// presentation triggers a match.
var (
	emojiClusterSetOnce sync.Once
	emojiClusterSet     map[string]struct{}
)

func initEmojiClusterSet() {
	set := make(map[string]struct{}, 4096)
	for _, u := range emojilibCodeMap() {
		// kyokomi appends a trailing space for Sprint-style use; strip it.
		canonical := strings.TrimRight(u, " ")
		if canonical == "" {
			continue
		}
		set[canonical] = struct{}{}

		// Also insert the VS16-stripped form for source text that
		// uses bare codepoints without the variation selector.
		stripped := stripVS16(canonical)
		if stripped != canonical && stripped != "" {
			set[stripped] = struct{}{}
		}
	}
	emojiClusterSet = set
}

func isKnownEmojiCluster(cluster string) bool {
	emojiClusterSetOnce.Do(initEmojiClusterSet)
	_, ok := emojiClusterSet[cluster]
	return ok
}

func stripVS16(s string) string {
	if !strings.ContainsRune(s, vs16) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == vs16 {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// emojilibCodeMap returns the standard-emoji shortcode→glyph table
// (iamcal-derived). Kept as a thin indirection for the cluster-set
// initializer above.
func emojilibCodeMap() map[string]string {
	return slackCodeMap
}
