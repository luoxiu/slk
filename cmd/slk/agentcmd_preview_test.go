package main

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	slackclient "github.com/luoxiu/slk/internal/slack"
)

// Callers trust preview to say what a send posts, so it is held to the
// requests a send and an upload make.
func TestAgentPreviewIsWhatSendPosts(t *testing.T) {
	file := writeTestFile(t, t.TempDir(), "a.txt", "alpha")
	for _, text := range []string{
		"改成 `x`，好 了。**粗**：说明 *a*、_b_ 好",
		"见：https://example.com/a，[文档](https://example.com/b) <@U123ABC> <!here> :tada:",
		"[x](!channel) & <b>",
		"- **一**：说明\n    - 二\n1. 三\n\n> 引用\n```\n**x**\n```",
		"  两边 有空格  ",
	} {
		env, stdout, stderr := agentTestEnv(map[string]string{"SLK_SAFE_MODE": "1"}, func(context.Context, string, string) (*slackclient.Client, error) {
			t.Error("preview opened a client")
			return nil, errors.New("no client")
		})
		if code := runAgent(context.Background(), env, []string{"message", "preview", "--", text}); code != 0 {
			t.Fatalf("preview %q: exit %d, stderr %s", text, code, stderr)
		}
		var got struct {
			Blocks      any    `json:"blocks"`
			FileComment string `json:"file_comment"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatal(err)
		}

		srv := writeFake(t, nil)
		if code, _, errOut := runWrite(t, srv, nil, "message", "send", "C123", "--", text); code != 0 {
			t.Fatalf("send %q: exit %d, stderr %s", text, code, errOut)
		}
		var sent any
		if err := json.Unmarshal([]byte(srv.requestTo(t, "/api/chat.postMessage").form.Get("blocks")), &sent); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Blocks, sent) {
			t.Errorf("preview %q blocks\n got  %v\n send posts %v", text, got.Blocks, sent)
		}

		up := newUploadFake(t, 0, "")
		if code, _, errOut := runUpload(t, up, "message", "send", "C123", "--attach", file, "--", text); code != 0 {
			t.Fatalf("upload %q: exit %d, stderr %s", text, code, errOut)
		}
		if want := up.requestTo(t, "/api/files.completeUploadExternal").form.Get("initial_comment"); got.FileComment != want {
			t.Errorf("preview %q file_comment %q, upload posts %q", text, got.FileComment, want)
		}
	}
}
