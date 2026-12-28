// Package slackfmt reads Slack-formatted message text ("mrkdwn").
package slackfmt

import (
	"regexp"
)

var (
	userMentionRe = regexp.MustCompile(`<@([A-Z0-9]+)>`)
)

// MentionedUserIDs returns the user IDs of every <@U…> mention in text,
// in order, duplicates included.
func MentionedUserIDs(text string) []string {
	matches := userMentionRe.FindAllStringSubmatch(text, -1)
	ids := make([]string, 0, len(matches))
	for _, m := range matches {
		ids = append(ids, m[1])
	}
	return ids
}
