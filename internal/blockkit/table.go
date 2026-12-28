package blockkit

import (
	"strings"

	"github.com/slack-go/slack"

	"github.com/luoxiu/slk/internal/emoji"
)

// RichTextToPlain is RichTextToMrkdwn without markup, for text shown
// verbatim (a table cell): styles are dropped, links show their label
// (or URL), mentions their ID (@here for a broadcast), and emoji their glyph — or their
// :shortcode: when the glyph is a multi-codepoint sequence whose width
// terminals disagree on (emoji.ResolveShortcodesInText, the rule the
// message body uses). Newlines become spaces, and the items of a list
// are separated by a space, so a cell stays on one row.
func RichTextToPlain(rt RichTextBlock) string {
	var b strings.Builder
	for _, e := range rt.Elements {
		var inline []slack.RichTextSectionElement
		switch v := e.(type) {
		case *slack.RichTextSection:
			inline = v.Elements
		case *slack.RichTextPreformatted:
			inline = v.Elements
		case *slack.RichTextQuote:
			inline = v.Elements
		case *slack.RichTextList:
			for _, item := range v.Elements {
				if s, ok := item.(*slack.RichTextSection); ok {
					if len(inline) > 0 {
						inline = append(inline, slack.NewRichTextSectionTextElement(" ", nil))
					}
					inline = append(inline, s.Elements...)
				}
			}
		}
		if b.Len() > 0 && len(inline) > 0 {
			b.WriteByte(' ')
		}
		for _, el := range inline {
			b.WriteString(inlineToPlain(el))
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// inlineToPlain is inlineToMrkdwn without markup, for RichTextToPlain.
func inlineToPlain(e slack.RichTextSectionElement) string {
	switch v := e.(type) {
	case *slack.RichTextSectionTextElement:
		return v.Text
	case *slack.RichTextSectionLinkElement:
		if v.Text != "" {
			return v.Text
		}
		return v.URL
	case *slack.RichTextSectionUserElement:
		return "@" + v.UserID
	case *slack.RichTextSectionChannelElement:
		return "#" + v.ChannelID
	case *slack.RichTextSectionUserGroupElement:
		return "@" + v.UsergroupID
	case *slack.RichTextSectionBroadcastElement:
		return "@" + v.Range
	case *slack.RichTextSectionTeamElement:
		return "@" + v.TeamID
	case *slack.RichTextSectionEmojiElement:
		// Skin tones are dropped, as in the body: a lone tone modifier
		// would otherwise render as its own swatch.
		return emoji.ResolveShortcodesInText(":" + v.Name + ":")
	case *slack.RichTextSectionUnknownElement:
		if m, ok := linkMention(v); ok {
			if m.Text != "" {
				return m.Text
			}
			return m.URL
		}
		return ""
	}
	// Dates and colours: inlineToMrkdwn already gives their plain text.
	return inlineToMrkdwn(e)
}
