package mrkdwn

import (
	"slices"
	"strings"
	"testing"

	"github.com/slack-go/slack"
)

// Fork: a bare URL right after or before text written without spaces
// (Chinese, Japanese, Korean) or a non-ASCII punctuation mark is linked
// by itself, the text around it left out (cjk_url.go). Upstream's parser
// links "见：https://…" whole, a URL that goes nowhere.

// sectionLinks returns the URLs of every link in blk, in order, and the
// text of every text and link element, concatenated.
func sectionLinks(blk *slack.RichTextBlock) (links []string, text string) {
	var b strings.Builder
	var walk func(els []slack.RichTextSectionElement)
	walk = func(els []slack.RichTextSectionElement) {
		for _, e := range els {
			switch e := e.(type) {
			case *slack.RichTextSectionLinkElement:
				links = append(links, e.URL)
				b.WriteString(e.Text)
			case *slack.RichTextSectionTextElement:
				b.WriteString(e.Text)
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
		case *slack.RichTextQuote:
			walk(el.Elements)
		}
	}
	return links, b.String()
}

func TestConvert_URLNextToCJK(t *testing.T) {
	cases := []struct {
		in, text string
		links    []string
	}{
		{"能看到：https://example.com/a?b=1", "能看到：https://example.com/a?b=1", []string{"https://example.com/a?b=1"}},
		{"（https://example.com/a）", "（https://example.com/a）", []string{"https://example.com/a"}},
		{"「https://example.com/a」，好", "「https://example.com/a」，好", []string{"https://example.com/a"}},
		{"中文https://example.com/a 后面", "中文https://example.com/a 后面", []string{"https://example.com/a"}},
		{"*见：https://example.com/a*", "见：https://example.com/a", []string{"https://example.com/a"}},
		{"见：https://example.com/a_b_c?x=1", "见：https://example.com/a_b_c?x=1", []string{"https://example.com/a_b_c?x=1"}},
		{"- 一：https://one.example\n- 二：https://two.example", "一：https://one.example二：https://two.example",
			[]string{"https://one.example", "https://two.example"}},
		{"见　https://example.com/a", "见　https://example.com/a", []string{"https://example.com/a"}},
		{"日本語のテキストhttps://example.jp/a", "日本語のテキストhttps://example.jp/a", []string{"https://example.jp/a"}},
		{"한국어https://example.kr", "한국어https://example.kr", []string{"https://example.kr"}},
		{"邮件foo@example.com 后面", "邮件foo@example.com 后面", []string{"mailto:foo@example.com"}},
		{"（*https://example.com/a*）", "（*https://example.com/a*）", []string{"https://example.com/a"}},
		// Without a scheme the runes after the domain stay in its last
		// label, no TLD matches, and nothing is linked, as upstream.
		{"见example.com。", "见example.com。", nil},
		// A solo rune ends a bare URL's path, as a space does.
		{"https://example.com/中文", "https://example.com/中文", []string{"https://example.com/"}},
		// Not bare URLs: unchanged.
		{"`见：https://example.com`", "见：https://example.com", nil},
		{"[见：x](https://example.com/中文)", "见：x", []string{"https://example.com/中文"}},
		{"<https://example.com/中文|见>", "见", []string{"https://example.com/中文"}},
		{"see https://example.com/a", "see https://example.com/a", []string{"https://example.com/a"}},
		{"café https://example.com", "café https://example.com", []string{"https://example.com"}},
	}
	for _, tc := range cases {
		blk := Convert(tc.in)
		if blk == nil {
			t.Errorf("Convert(%q) = nil", tc.in)
			continue
		}
		links, text := sectionLinks(blk)
		if !slices.Equal(links, tc.links) {
			t.Errorf("Convert(%q) links = %q, want %q\n%s", tc.in, links, tc.links, blockJSON(blk))
		}
		if text != tc.text {
			t.Errorf("Convert(%q) text = %q, want %q", tc.in, text, tc.text)
		}
	}
}

func TestTypesAsBareUrl_SoloRuneEndsIt(t *testing.T) {
	if !TypesAsBareUrl("https://example.com/a") {
		t.Error("an ASCII URL does not type as bare")
	}
	if TypesAsBareUrl("https://example.com/中文") {
		t.Error("a URL with Han in its path types as bare; typed, its link would stop at the Han")
	}
}

// The cut leaves every other rule upstream's: these bold exactly when
// upstream's parser bolds them.
func TestConvert_SoloRunesKeepUpstreamBold(t *testing.T) {
	cases := []struct {
		in   string
		bold string // "" when nothing is bold
	}{
		{"*粗体*：说明", "粗体"},
		{"*粗体*，一整条", "粗体"},
		{"*粗体*说明", "粗体"},
		{"这次 *不推 main*，等你", "不推 main"},
		{"a *b*：c", "b"},
		{"这是*粗体*呢", ""},
		{"*见：https://example.com/a*", "见：https://example.com/a"},
	}
	for _, tc := range cases {
		var bold strings.Builder
		for _, el := range Convert(tc.in).Elements {
			s, ok := el.(*slack.RichTextSection)
			if !ok {
				continue
			}
			for _, e := range s.Elements {
				switch e := e.(type) {
				case *slack.RichTextSectionTextElement:
					if e.Style != nil && e.Style.Bold {
						bold.WriteString(e.Text)
					}
				case *slack.RichTextSectionLinkElement:
					if e.Style != nil && e.Style.Bold {
						bold.WriteString(e.Text)
					}
				}
			}
		}
		if bold.String() != tc.bold {
			t.Errorf("Convert(%q) bold = %q, want %q", tc.in, bold.String(), tc.bold)
		}
	}
}
