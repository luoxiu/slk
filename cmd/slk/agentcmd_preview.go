// This file implements message preview: the conversion a send does,
// without the send. It never opens a client, so it reaches neither
// Slack nor the keychain and works signed out.

package main

import (
	"context"

	"github.com/luoxiu/slk/internal/slack/mrkdwn"
	"github.com/slack-go/slack"
)

type agentPreviewResult struct {
	OK bool `json:"ok"`
	// Blocks is what send, a reply, a scheduled send, edit and a draft post.
	Blocks []slack.Block `json:"blocks"`
	// FileComment is what send --attach posts instead: text, whose
	// styles Slack reads by its own rules.
	FileComment string `json:"file_comment"`
}

func runAgentMessagePreview(_ context.Context, env *agentEnv, args []string) error {
	f := newAgentFlags(env, "message preview")
	f.workspace() // accepted as everywhere; the conversion is the same in all
	pos, err := f.parseExact(args, "text")
	if err != nil {
		return err
	}
	text := agentBody(pos[0])
	block := mrkdwn.Convert(text)
	if block == nil {
		return f.usageError("<text> is empty")
	}
	return env.writeJSON(agentPreviewResult{
		OK:          true,
		Blocks:      []slack.Block{block},
		FileComment: agentFileComment(text),
	})
}
