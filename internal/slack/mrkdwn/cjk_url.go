package mrkdwn

// Fork (luoxiu/slk): a typed URL ends at text written without spaces
// between words (Chinese, Japanese, Korean) and at a non-ASCII
// punctuation mark, symbol or space, as it ends at an ASCII space.
// Chinese puts no space before or after a URL ("能看到：https://x，谢谢",
// "（https://x）", "中文https://x"), and the lexer reads those runes as
// word characters, so the bare-URL parsers take the text around a URL
// into it: the link's URL becomes "能看到：https://x，谢谢", which goes
// nowhere. Upstream's own 49c011f7 linked only the URL; the parser
// rewrite lost it.
//
// The fix sits after the bare-URL parsers (cutAtSoloRunes, applied in
// sectionElement) instead of in the lexer, so the tokens, and with
// them every other rule (bold, italic, strike boundaries), stay
// upstream's. TypesAsBareUrl follows it (hasSoloRune), so a link whose
// URL holds such a rune keeps its explicit form when a message is
// turned back into what a person types.

import (
	"strings"
	"unicode"

	pstrings "github.com/okneniz/parsec/strings"
	"github.com/slack-go/slack"
)

// isSoloRune reports whether r ends a bare URL: a letter of a script
// written without spaces between words, or a non-ASCII punctuation
// mark, symbol or space ('：', '（', '，', '　').
func isSoloRune(r rune) bool {
	if r < 0x80 {
		return false
	}
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) ||
		unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r)
}

// hasSoloRune reports whether s holds a rune that ends a bare URL.
func hasSoloRune(s string) bool {
	return strings.IndexFunc(s, isSoloRune) >= 0
}

// cutAtSoloRunes wraps a bare-link parser: a link it parsed whose text
// holds a solo rune is cut there, into the links its runs of other
// runes parse as and plain text for the rest, all in the link's style.
func cutAtSoloRunes(p parserInline) parserInline {
	return func(state *mdState, buf buffer) ([]slack.RichTextSectionElement, mdErr) {
		els, err := p(state, buf)
		if err != nil || len(els) != 1 {
			return els, err
		}
		l, ok := els[0].(*slack.RichTextSectionLinkElement)
		if !ok || !hasSoloRune(l.Text) {
			return els, err
		}
		return splitAtSoloRunes(l.Text, l.Style), nil
	}
}

// splitAtSoloRunes splits s into runs of solo runes, which stay text,
// and runs of other runes, each of which may start with a bare link.
func splitAtSoloRunes(s string, style *slack.RichTextSectionTextStyle) []slack.RichTextSectionElement {
	var out []slack.RichTextSectionElement
	text := func(t string) {
		if t != "" {
			out = append(out, slack.NewRichTextSectionTextElement(t, copy(style)))
		}
	}
	rs := []rune(s)
	for i := 0; i < len(rs); {
		solo := isSoloRune(rs[i])
		j := i
		for j < len(rs) && isSoloRune(rs[j]) == solo {
			j++
		}
		run := rs[i:j]
		i = j
		if solo {
			text(string(run))
			continue
		}
		link, n := leadingBareLink(run, style)
		if link != nil {
			out = append(out, link)
		}
		text(string(run[n:]))
	}
	return mergeSectionElements(out...)
}

// leadingBareLink parses a bare link (email, else URL, the order
// sectionElement tries them in) at the start of run, and returns it
// with the number of runes it took; nil and 0 when run starts with none.
func leadingBareLink(run []rune, style *slack.RichTextSectionTextStyle) (slack.RichTextSectionElement, int) {
	for _, p := range []func(*mdState, buffer) (slack.RichTextSectionElement, mdErr){bareLinkEmail, bareLinkURL} {
		buf := pstrings.Buffer(run)
		link, err := p(&mdState{style: copy(style)}, buf)
		if err == nil {
			// The run holds no newline, so the column is the offset.
			return link, int(buf.Position().Column())
		}
	}
	return nil, 0
}
