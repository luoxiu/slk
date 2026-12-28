package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luoxiu/slk/internal/slack/mrkdwn"
	"github.com/slack-go/slack"
)

func TestAgentBody(t *testing.T) {
	cases := []struct{ in, want string }{
		{"**done**", "*done*"},
		{"a **b c** d", "a *b c* d"},
		{"**a** and **b**", "*a* and *b*"},
		{"(**a**)", "(*a*)"},
		{"**a**, then", "*a*, then"},
		{"line\n**bold** start\nend **bold**", "line\n*bold* start\nend *bold*"},
		{"- **一**：说明", "- *一* ：说明"},
		// A word rune touching the pair gets a space, or mrkdwn would
		// show the stars.
		{"这是**粗体**呢", "这是 *粗体* 呢"},
		{"**粗体**：说明", "*粗体* ：说明"},
		{"（**粗**）", "（ *粗* ）"},
		{"a**b**c", "a *b* c"},
		// mrkdwn as typed is kept.
		{"*bold* _it_ ~st~", "*bold* _it_ ~st~"},
		{"<https://example.com|**x**>", "<https://example.com|*x*>"},
		// Not markdown bold.
		{"2**10", "2**10"},
		{"** a **", "** a **"},
		{"**a\nb**", "**a\nb**"},
		{"****", "****"},
		// Code is left alone.
		{"`**x**`", "`**x**`"},
		{"run `a **b**` then **c**", "run `a **b**` then *c*"},
		{"```\n**x**\n```\n**y**", "```\n**x**\n```\n*y*"},
		{"```go\nx := 2**3 // **no**\n```", "```go\nx := 2**3 // **no**\n```"},
		// An unclosed backtick, or one whose code would cross a line, is text.
		{"a ` **b**", "a ` *b*"},
		{"`a\n**b**`", "`a\n*b*`"},
	}
	for _, tc := range cases {
		if got := agentBody(tc.in); got != tc.want {
			t.Errorf("agentBody(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// boldAndStars returns the bold text in a converted block and whether a
// '*' is left in any text.
func boldAndStars(blk *slack.RichTextBlock) (bold string, stars bool) {
	var b strings.Builder
	walk := func(els []slack.RichTextSectionElement) {
		for _, e := range els {
			if e, ok := e.(*slack.RichTextSectionTextElement); ok {
				if e.Style != nil && e.Style.Bold {
					b.WriteString(e.Text + "|")
				}
				stars = stars || strings.Contains(e.Text, "*")
			}
		}
	}
	for _, el := range blk.Elements {
		switch el := el.(type) {
		case *slack.RichTextSection:
			walk(el.Elements)
		case *slack.RichTextList:
			for _, item := range el.Elements {
				if s, ok := item.(*slack.RichTextSection); ok {
					walk(s.Elements)
				}
			}
		}
	}
	return b.String(), stars
}

// What agentBody writes is bold to the conversion every send goes through
// (internal/slack/mrkdwn), stars gone, Chinese text around it
// included. A change in that parser's word boundaries fails this.
func TestAgentBodyBoldsInMrkdwn(t *testing.T) {
	cases := []struct{ in, bold string }{
		{"**done**", "done|"},
		{"这是**粗体**呢，还有 别的", "粗体|"},
		{"**粗体**：说明，还有 别的", "粗体|"},
		{"这次**不推 main**，等你点头 再说", "不推 main|"},
		{"（**粗**）和 **a**、**b**。", "粗|a|b|"},
		{"- **一**：说明\n- **二**：说明", "一|二|"},
	}
	for _, tc := range cases {
		got, stars := boldAndStars(mrkdwn.Convert(agentBody(tc.in)))
		if got != tc.bold || stars {
			t.Errorf("Convert(agentBody(%q)): bold %q, stars left %v; want bold %q, no stars", tc.in, got, stars, tc.bold)
		}
	}
}

// Every command that writes text sends markdown's **bold** as bold.
func TestAgentBoldReachesEveryWrite(t *testing.T) {
	const in = "这是**粗体**呢"
	wantBlocks := func(t *testing.T, what, blocks string) {
		t.Helper()
		if !strings.Contains(blocks, `"text":"粗体","style":{"bold":true}`) || strings.Contains(blocks, "*") {
			t.Errorf("%s blocks = %s, want 粗体 bold and no '*'", what, blocks)
		}
	}

	t.Run("send", func(t *testing.T) {
		srv := writeFake(t, nil)
		if code, _, errOut := runWrite(t, srv, nil, "message", "send", "C123", in); code != 0 {
			t.Fatalf("exit %d, stderr %s", code, errOut)
		}
		wantBlocks(t, "chat.postMessage", srv.requestTo(t, "/api/chat.postMessage").form.Get("blocks"))
	})
	t.Run("reply", func(t *testing.T) {
		srv := writeFake(t, nil)
		if code, _, errOut := runWrite(t, srv, nil, "message", "send", writeMsgLink, in); code != 0 {
			t.Fatalf("exit %d, stderr %s", code, errOut)
		}
		wantBlocks(t, "chat.postMessage", srv.requestTo(t, "/api/chat.postMessage").form.Get("blocks"))
	})
	t.Run("edit", func(t *testing.T) {
		srv := writeFake(t, nil)
		if code, _, errOut := runWrite(t, srv, nil, "message", "edit", writeMsgLink, in); code != 0 {
			t.Fatalf("exit %d, stderr %s", code, errOut)
		}
		wantBlocks(t, "chat.update", srv.requestTo(t, "/api/chat.update").form.Get("blocks"))
	})
	t.Run("scheduled send", func(t *testing.T) {
		srv := scheduleFake(t, scheduleEcho(t))
		at := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
		if code, _, errOut := runRead(t, srv, "message", "send", "C123", in, "--at", at); code != 0 {
			t.Fatalf("exit %d, stderr %s", code, errOut)
		}
		wantBlocks(t, "drafts.create", srv.requestTo(t, "/api/drafts.create").form.Get("blocks"))
	})
	t.Run("draft create", func(t *testing.T) {
		srv := draftCreateFake(t)
		if code, _, errOut := runRead(t, srv, "message", "draft", "create", "C123", in); code != 0 {
			t.Fatalf("exit %d, stderr %s", code, errOut)
		}
		wantBlocks(t, "drafts.create", srv.requestTo(t, "/api/drafts.create").form.Get("blocks"))
	})
	t.Run("draft update", func(t *testing.T) {
		srv := newFormFake(t, map[string]func(url.Values) string{
			"/api/drafts.list":   readFixed(draftsListBody(draftChannelJSON)),
			"/api/drafts.update": readFixed(`{"ok":true,"draft":` + draftChannelJSON + `}`),
		})
		if code, _, errOut := runRead(t, srv, "message", "draft", "update", "Dr01", in); code != 0 {
			t.Fatalf("exit %d, stderr %s", code, errOut)
		}
		wantBlocks(t, "drafts.update", srv.requestTo(t, "/api/drafts.update").form.Get("blocks"))
	})
	// A file's comment: TestAgentSendAttachCommentIsMrkdwn.
}
