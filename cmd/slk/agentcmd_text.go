package main

// Message text from an agent: Slack mrkdwn, the composer's input, plus
// markdown's **bold**.
//
// slk's composer takes Slack mrkdwn (*bold*, _italic_, ~strike~) since
// upstream 0.50, where **x** is not bold: it goes out as "*" + bold x +
// "*". Agents write markdown, as the Slack MCP and every drafting rule
// they follow do, so agentBody turns their **x** into *x* before any
// text reaches the composer's conversion (send, reply, schedule, edit,
// draft create and update, a file's comment). Everything else is left
// as typed, *x* included.

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// agentBoldRe matches markdown's **x** on one line: x starts and ends
// with neither a space nor a '*', as markdown needs for bold.
var agentBoldRe = regexp.MustCompile(`\*\*([^\s*](?:[^\n]*?[^\s*])??)\*\*`)

// agentMrkdwnPunct is the ASCII punctuation the mrkdwn lexer reads as
// punctuation (internal/slack/mrkdwn, lex); every other non-space rune is
// part of a word.
const agentMrkdwnPunct = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

// agentBody returns text with each markdown **x** outside code made the
// mrkdwn *x*. mrkdwn bolds *x* only at a word boundary, so where a word
// rune touches the pair ("这是**粗体**呢": Chinese puts no spaces between
// words), a space goes in on that side; without it the stars would show.
// Inline code (`…`) and code blocks (```…```) are left alone.
func agentBody(text string) string {
	if !strings.Contains(text, "**") {
		return text
	}
	var b strings.Builder
	for len(text) > 0 {
		i := strings.IndexByte(text, '`')
		if i < 0 {
			b.WriteString(agentBold(text))
			break
		}
		b.WriteString(agentBold(text[:i]))
		text = text[i:]
		fence := "`"
		if strings.HasPrefix(text, "```") {
			fence = "```"
		}
		end := strings.Index(text[len(fence):], fence)
		if end < 0 || (fence == "`" && strings.Contains(text[1:1+end], "\n")) {
			// An unclosed backtick is text; inline code ends at its line.
			b.WriteString(fence)
			text = text[len(fence):]
			continue
		}
		n := len(fence) + end + len(fence)
		b.WriteString(text[:n])
		text = text[n:]
	}
	return b.String()
}

// agentBold rewrites the **x** in s, which holds no code.
func agentBold(s string) string {
	matches := agentBoldRe.FindAllStringSubmatchIndex(s, -1)
	if matches == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		b.WriteString(s[last:m[0]])
		if r, _ := utf8.DecodeLastRuneInString(s[:m[0]]); m[0] > 0 && agentWordRune(r) {
			b.WriteByte(' ')
		}
		b.WriteString("*" + s[m[2]:m[3]] + "*")
		if r, _ := utf8.DecodeRuneInString(s[m[1]:]); m[1] < len(s) && agentWordRune(r) {
			b.WriteByte(' ')
		}
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// agentWordRune reports whether r is part of a word to the mrkdwn
// lexer, so a '*' touching it is not a bold delimiter.
func agentWordRune(r rune) bool {
	return !unicode.IsSpace(r) && !strings.ContainsRune(agentMrkdwnPunct, r)
}
