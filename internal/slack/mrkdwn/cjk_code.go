package mrkdwn

// Chinese and Japanese put full-width punctuation right against inline
// code, with no space: "改成 `x`，好". The lexer reads those runes as word
// characters (cjk_url.go says why it stays that way), so a backtick also
// looks at the rune beside it: '，' bounds code as ',' does, while '改'
// still belongs to the word.
//
// Only backticks do. '*', '_' and '~' next to such punctuation are as
// often wildcards, paths and masked names ("（*.go、*.md）", "~/a、~/b",
// "li***，"), which nothing in the text tells from a style.

import (
	"unicode"
	"unicode/utf8"
)

// codeOpensAfter reports whether a backtick between the runes before and
// next opens code because before is full-width punctuation.
func codeOpensAfter(before, next rune) bool {
	return isWidePunct(before) && next != '`' && !loneInBrackets(before, next)
}

// codeClosesBefore reports whether a backtick between the runes before and
// next closes code because next is full-width punctuation.
func codeClosesBefore(before, next rune) bool {
	return isWidePunct(next) && before != '`' && !loneInBrackets(before, next)
}

// loneInBrackets reports whether the runes on both sides of a mark are
// full-width brackets or quotes around it, as in “`”.
func loneInBrackets(before, next rune) bool {
	return before >= 0x80 && unicode.In(before, unicode.Ps, unicode.Pi) &&
		next >= 0x80 && unicode.In(next, unicode.Pe, unicode.Pf)
}

// isWidePunct reports whether r is a non-ASCII punctuation mark, symbol or
// space ('，', '）', '—', '→', '　'), or the rune that ends an emoji such as ⚠️.
func isWidePunct(r rune) bool {
	const emojiStyle = 0xFE0F
	return r >= 0x80 && (unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r) || r == emojiStyle)
}

// nextRune returns the rune buf is at, 0 at its end.
func nextRune(buf buffer) rune {
	r, err := buf.Read(false)
	if err != nil {
		return 0
	}
	return r
}

func lastRune(t mdToken) rune {
	r, _ := utf8.DecodeLastRuneInString(string(t.Lexeme))
	return r
}
