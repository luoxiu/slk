package mrkdwn

import (
	"testing"

	"github.com/slack-go/slack"
)

// All three broadcasts notify people, with or without a label. Only the
// first of them did once, and the others went out as text without an error.
func TestConvert_Broadcasts(t *testing.T) {
	for in, want := range map[string]string{
		"<!here>":               "here",
		"<!channel>":            "channel",
		"<!everyone>":           "everyone",
		"<!here|here>":          "here",
		"<!channel|channel>":    "channel",
		"<!everyone|@everyone>": "everyone",
		// Not broadcasts: they stay as typed.
		"<!channels>":  "",
		"<!nobody>":    "",
		"@channel":     "",
		"`<!channel>`": "",
		// Backticks that don't make code still say it isn't meant.
		"看`<!channel>`吧":           "",
		"看`<!here>`吧":              "",
		"看`<!everyone|everyone>`吧": "",
		"``<!channel>``":           "",
		"看`先 <!channel> 再`吧":       "",
		"*看`<!channel>`吧*":         "",
		"改 `x`<!here>`y`":          "here",
		"*改 `x`<!channel>`y`*":     "channel",
		"<!channel> 看`x`吧":         "channel",
		"看`x`吧 <!channel>":         "channel",
		"it`s <!channel>":          "channel",
		"[x](!channel)":            "",
	} {
		got := ""
		for _, el := range Convert(in).Elements[0].(*slack.RichTextSection).Elements {
			if b, ok := el.(*slack.RichTextSectionBroadcastElement); ok {
				got += b.Range
			}
		}
		if got != want {
			t.Errorf("Convert(%q) notifies %q, want %q", in, got, want)
		}
	}
}
