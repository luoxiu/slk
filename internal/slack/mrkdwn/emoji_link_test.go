package mrkdwn

import (
	"strings"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

// A colon right before a link is text: ":https:" and ":[文档](https:" are
// no emoji.
func TestConvert_ColonBeforeLink(t *testing.T) {
	checkRuns(t, []struct{ in, want string }{
		{"地址:https://example.com/a", "地址:<https://example.com/a>"},
		{"see:http://example.com/a ok", "see:<http://example.com/a> ok"},
		{"see:(https://example.com/a) ok", "see:(<https://example.com/a>) ok"},
		{"文档:[需求](https://example.com/a)", "文档:<需求>"},
		{"文档:[a:b](https://example.com/a) 好", "文档:<a:b> 好"},
		{"文档:<https://example.com/a|需求> 好", "文档:<需求> 好"},
		{"邮箱:<mailto:a@example.com|小王> 好", "邮箱:<小王> 好"},
		{"服务:http://localhost:3000/a，再 看", "服务:<http://localhost:3000/a>，再 看"},
		{":smile:https://example.com/a", "(smile)<https://example.com/a>"},
		{":+1:[需求](https://example.com/a)", "(+1)<需求>"},
		// Not before a link: as it was.
		{":wave::skin-tone-2: :好的: :e-mail:", "(wave::skin-tone-2) (好的) (e-mail)"},
		{":tada:// 10:30:45", "(tada)// 10(30)45"},
		{":tada://，好 :tada://x 了", "(tada)//，好 (tada)//x 了"},
		{"见:这里[需求](https://example.com/a) 好", "见:这里<需求> 好"},
	})
}

// A mention between two colons is not part of an emoji's name: nobody
// would be notified.
func TestConvert_MentionBetweenColons(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"负责人:<@U1>，时间:今天", "负责人:{user U1}，时间:今天"},
		{"负责人:张三<@U1>，时间:今天", "负责人:张三{user U1}，时间:今天"},
		{"负责人:（<@U1>），时间:今天", "负责人:（{user U1}），时间:今天"},
		{"cc:<@U1|ann>,<@U2>:ok", "cc:{user U1},{user U2}:ok"},
		{"通知:<!here>，时间:今天", "通知:{broadcast here}，时间:今天"},
		{"值班:<!subteam^S1|@ops>，时间:今天", "值班:{usergroup S1}，时间:今天"},
		{"频道:<#C1|general>，时间:今天", "频道:{channel C1}，时间:今天"},
		{":smile:<@U1> <@U1>:smile: :smile::<@U1>", "{emoji smile}{user U1} {user U1}{emoji smile} {emoji smile}:{user U1}"},
		{"提醒:<!channel>，时间:今天", "提醒:{broadcast channel}，时间:今天"},
		// No mention between them: as it was.
		{"状态:*正常*，负责人:张三", "状态{emoji *正常*，负责人}张三"},
	} {
		var got strings.Builder
		for _, el := range Convert(tc.in).Elements[0].(*slack.RichTextSection).Elements {
			switch el := el.(type) {
			case *slack.RichTextSectionTextElement:
				got.WriteString(el.Text)
			case *slack.RichTextSectionUserElement:
				got.WriteString("{user " + el.UserID + "}")
			case *slack.RichTextSectionBroadcastElement:
				got.WriteString("{broadcast " + el.Range + "}")
			case *slack.RichTextSectionUserGroupElement:
				got.WriteString("{usergroup " + el.UsergroupID + "}")
			case *slack.RichTextSectionChannelElement:
				got.WriteString("{channel " + el.ChannelID + "}")
			case *slack.RichTextSectionEmojiElement:
				got.WriteString("{emoji " + el.Name + "}")
			}
		}
		if got.String() != tc.want {
			t.Errorf("Convert(%q) = %q, want %q", tc.in, got.String(), tc.want)
		}
	}
}

// Links whose ")" was typed full-width, one right after another, do not
// take twice the time for each.
func TestConvert_ManyUnclosedLinks(t *testing.T) {
	in := strings.Repeat("文档:[需求](https://example.com/a）、", 12) + "文档:[需求](https://example.com/b)"
	done := make(chan *slack.RichTextBlock, 1)
	go func() { done <- Convert(in) }()
	select {
	case blk := <-done:
		if _, text := sectionLinks(blk); !strings.HasPrefix(text, "文档:[需求](https://example.com/a）、文档:") {
			t.Errorf("text %q, want it as typed", text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still parsing after 5 s")
	}
}
