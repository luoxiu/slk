package mrkdwn

import (
	"strings"
	"testing"

	"github.com/slack-go/slack"
)

// inlineRuns writes the inline elements of blk with each styled run in
// brackets: [b:粗], [i:斜], [s:删], [c:码]; a link is <text>, an emoji (name).
func inlineRuns(blk *slack.RichTextBlock) string {
	var b strings.Builder
	mark := func(text string, st *slack.RichTextSectionTextStyle) {
		tag := ""
		if st != nil {
			for _, s := range []struct {
				on  bool
				tag string
			}{{st.Bold, "b"}, {st.Italic, "i"}, {st.Strike, "s"}, {st.Code, "c"}} {
				if s.on {
					tag += s.tag
				}
			}
		}
		if tag == "" {
			b.WriteString(text)
			return
		}
		b.WriteString("[" + tag + ":" + text + "]")
	}
	for _, el := range blk.Elements {
		s, ok := el.(*slack.RichTextSection)
		if !ok {
			continue
		}
		for _, e := range s.Elements {
			switch e := e.(type) {
			case *slack.RichTextSectionTextElement:
				mark(e.Text, e.Style)
			case *slack.RichTextSectionLinkElement:
				mark("<"+e.Text+">", e.Style)
			case *slack.RichTextSectionEmojiElement:
				mark("("+e.Name+")", e.Style)
			}
		}
	}
	return b.String()
}

func checkRuns(t *testing.T, cases []struct{ in, want string }) {
	t.Helper()
	for _, tc := range cases {
		if got := inlineRuns(Convert(tc.in)); got != tc.want {
			t.Errorf("Convert(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Full-width punctuation bounds inline code on both sides, as ASCII
// punctuation does (cjk_code.go). The text goes on after a space in each
// case: a mark followed by the last word of the message closes whatever
// that word is.
func TestConvert_CodeNextToFullWidthPunct(t *testing.T) {
	checkRuns(t, []struct{ in, want string }{
		{"改成 `x`，好 了", "改成 [c:x]，好 了"},
		{"改成 `x`。\n再接一行", "改成 [c:x]。\n再接一行"},
		{"结论：`x` 可以", "结论：[c:x] 可以"},
		{"`user_id`、`order_id` 要改", "[c:user_id]、[c:order_id] 要改"},
		{"（`x`）和「`*y*`」以及“`z`” 好", "（[c:x]）和「[c:*y*]」以及“[c:z]” 好"},
		{"`a`→`b`，✅`c` ⚠️`d`　好 了", "[c:a]→[c:b]，✅[c:c] ⚠️[c:d]　好 了"},
		{"把 `，` 换成 `、`，好 了", "把 [c:，] 换成 [c:、]，好 了"},
		{"见 https://example.com/a，`x`，好 了", "见 <https://example.com/a>，[c:x]，好 了"},
		// Text of a script without spaces is still part of a word.
		{"改成`x`，好 了", "改成`x`，好 了"},
		{"改成 `x`好 了", "改成 `x`好 了"},
		// Two marks in a row hold nothing, and stay.
		{"空的 ``，后面 `x`，好 了", "空的 ``，后面 [c:x]，好 了"},
		{"（``）和 `x`，好 了", "（``）和 [c:x]，好 了"},
		// A mark alone in brackets or quotes is one being talked about.
		{"记号“`”和“`” 好", "记号“`”和“`” 好"},
	})
}

// Bold, italic and strike keep their own rule: full-width punctuation
// against a single mark leaves it showing. "**bold**" gets a space
// before it comes here (agentBody).
func TestConvert_OtherStylesKeepTheirBounds(t *testing.T) {
	for _, in := range []string{
		"改成 *x*，好 了",
		"改成 _x_，好 了",
		"改成 ~x~，好 了",
		"只看（*.go、*.md）两种 文件",
		"产物在：~/a/x、~/b/y。\n接着",
		"环境（*-dev、*-prod） 好",
		"客户 li***，好 了",
	} {
		if got := inlineRuns(Convert(in)); got != in {
			t.Errorf("Convert(%q) = %q, want it as typed", in, got)
		}
	}
}

// The mark that ends code is not the start of the next: full-width
// punctuation opens code only after an even number of backticks in the
// line, and closes it only after an odd one. Else the text between two
// pieces of code turns into code, and a mention in it notifies nobody.
func TestConvert_CodeEndingInPunctBeforeText(t *testing.T) {
	for _, in := range []string{
		"把`确定删除？`改掉，@张三 看下`“取消”`，好 了",
		"改`src/`目录，看下`（旧）`，好 了",
		"把`确定删除？`改成`“确定”`，好 了",
		// Marks before it that open nothing make the parser read the line again.
		"*甲 _乙 ~丙 [丁 :戊 把`确定？`改掉，看下`“取消”`，好 了",
	} {
		if got := inlineRuns(Convert(in)); got != in {
			t.Errorf("Convert(%q) = %q, want it as typed", in, got)
		}
	}
	for _, in := range []string{
		"把`确定删除？`改掉，<@U1> 看下`“取消”`，好 了",
		"标题`备注：`后面，<!here>别漏了`（选填）`，好 了",
		"*甲 _乙 [丁 :戊 把`确定？`改掉，<@U1> 看下`“取消”`，好 了",
	} {
		blk := Convert(in)
		found := false
		for _, el := range blk.Elements[0].(*slack.RichTextSection).Elements {
			switch el.(type) {
			case *slack.RichTextSectionUserElement, *slack.RichTextSectionBroadcastElement:
				found = true
			}
		}
		if !found {
			t.Errorf("Convert(%q) lost its mention: %s", in, blockJSON(blk))
		}
	}
	checkRuns(t, []struct{ in, want string }{
		// Reading the line again changes nothing for code after it, and each line counts anew.
		{"*甲 _乙 ~丙 [丁 :戊 改成 `x`，好 了", "*甲 _乙 ~丙 [丁 :戊 改成 [c:x]，好 了"},
		{"落单 ` 一个\n改成 `x`，好 了", "落单 ` 一个\n改成 [c:x]，好 了"},
	})
}
