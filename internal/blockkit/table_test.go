package blockkit

import (
	"testing"

	"github.com/slack-go/slack"
)

func cell(s string) *slack.RichTextBlock {
	return slack.NewRichTextBlock("", slack.NewRichTextSection(slack.NewRichTextSectionTextElement(s, nil)))
}

func TestParseTable(t *testing.T) {
	in := &slack.TableBlock{
		Type: slack.MBTTable,
		Rows: [][]*slack.RichTextBlock{{cell("ε"), cell("Coverage")}, {cell("0.19"), nil}},
		ColumnSettings: []slack.ColumnSetting{
			{Align: slack.ColumnAlignmentLeft}, {Align: slack.ColumnAlignmentRight},
		},
	}
	got := Parse(slack.Blocks{BlockSet: []slack.Block{in}})
	tb, ok := got[0].(TableBlock)
	if !ok {
		t.Fatalf("parsed %T, want TableBlock", got[0])
	}
	if len(tb.Rows) != 2 || tb.Rows[0][0] != "ε" || tb.Rows[1][1] != "" {
		t.Errorf("rows = %q", tb.Rows)
	}
	if len(tb.Align) != 2 || tb.Align[1] != "right" {
		t.Errorf("align = %q", tb.Align)
	}
}

func TestRichTextToPlain(t *testing.T) {
	bold := &slack.RichTextSectionTextStyle{Bold: true}
	rt := RichTextBlock{Elements: []slack.RichTextElement{
		slack.NewRichTextSection(
			slack.NewRichTextSectionTextElement("bold", bold),
			slack.NewRichTextSectionTextElement(" and\nmore ", nil),
			slack.NewRichTextSectionLinkElement("https://x.example", "label", nil),
			slack.NewRichTextSectionTextElement(" ", nil),
			slack.NewRichTextSectionUserElement("U1", nil),
			slack.NewRichTextSectionTextElement(" ", nil),
			slack.NewRichTextSectionEmojiElement("tada", 0, nil),
		),
	}}
	if got, want := RichTextToPlain(rt), "bold and more label @U1 🎉"; got != want {
		t.Errorf("RichTextToPlain = %q, want %q", got, want)
	}
}

// Mentions a table cell cannot resolve show as plain @tokens and link
// mentions as their label, never as Slack's <!...> / <url|label> wire
// form, which TableToText would draw verbatim.
func TestRichTextToPlain_NoWireTokens(t *testing.T) {
	rt := RichTextBlock{Elements: []slack.RichTextElement{
		slack.NewRichTextSection(
			slack.NewRichTextSectionBroadcastElement("here"),
			slack.NewRichTextSectionTextElement(" ", nil),
			slack.NewRichTextSectionUserGroupElement("S1"),
			slack.NewRichTextSectionTextElement(" ", nil),
			slack.NewRichTextSectionTeamElement("T1", nil),
			slack.NewRichTextSectionTextElement(" ", nil),
			&slack.RichTextSectionUnknownElement{Type: "message_mention", Raw: `{"type":"message_mention","url":"https://x.slack.com/archives/C1/p1","text":"that thread"}`},
			slack.NewRichTextSectionTextElement(" ", nil),
			&slack.RichTextSectionUnknownElement{Type: "attachment_mention", Raw: `{"type":"attachment_mention","url":"https://linear.app/x/1"}`},
		),
	}}
	if got, want := RichTextToPlain(rt), "@here @S1 @T1 that thread https://linear.app/x/1"; got != want {
		t.Errorf("RichTextToPlain = %q, want %q", got, want)
	}
}

// Emoji resolve to glyphs here, not later in the mrkdwn pass, so the
// width TableToText measures is the width drawn. A skin tone is
// dropped; a multi-codepoint glyph (❤️ is ❤ + VS16) keeps its shortcode,
// as in the message body.
func TestRichTextToPlain_Emoji(t *testing.T) {
	rt := RichTextBlock{Elements: []slack.RichTextElement{
		slack.NewRichTextSection(
			slack.NewRichTextSectionEmojiElement("white_check_mark", 0, nil),
			slack.NewRichTextSectionEmojiElement("+1", 3, nil),
			slack.NewRichTextSectionTextElement(" ", nil),
			slack.NewRichTextSectionEmojiElement("heart", 0, nil),
		),
	}}
	if got, want := RichTextToPlain(rt), "✅ 👍 :heart:"; got != want {
		t.Errorf("RichTextToPlain = %q, want %q", got, want)
	}
}

func TestRichTextToPlain_ListItemsAreSeparated(t *testing.T) {
	item := func(s string) slack.RichTextElement {
		return slack.NewRichTextSection(slack.NewRichTextSectionTextElement(s, nil))
	}
	list := slack.NewRichTextList(slack.RTEListBullet, 0, item("alpha"), item("beta"), item("gamma"))
	rt := RichTextBlock{Elements: []slack.RichTextElement{list}}
	if got, want := RichTextToPlain(rt), "alpha beta gamma"; got != want {
		t.Errorf("RichTextToPlain = %q, want %q", got, want)
	}
}
