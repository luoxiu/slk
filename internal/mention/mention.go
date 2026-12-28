// Package mention detects whether Slack message text mentions the
// authenticated user, for the `mentions_me` field of `slk listen`.
package mention

import "strings"

// InText reports whether text contains a direct mention of selfUserID, or a
// channel-wide broadcast that includes them.
//
// Recognized forms are Slack's wire encodings: <@Uxxxx> for a direct mention
// and <!here>, <!channel>, <!everyone> for broadcasts. The angle brackets are
// required, so a bare user ID in prose is not a mention, and <@U123ABC> does
// not match a selfUserID of "U123".
//
// Two forms are NOT matched, so a mention can be missed but never made up:
//
//   - Pipe-labeled variants (<@Uxxxx|name>, <!here|@here>). Message events
//     carry the bare form; the labeled one has been seen in
//     search.messages snippets, which do not pass through here.
//   - User group mentions (<!subteam^Sxxxx>). Resolving one takes the
//     user's own group memberships, which slk does not load.
//
// An empty selfUserID matches no direct mention; broadcasts still match.
func InText(text, selfUserID string) bool {
	if selfUserID != "" && strings.Contains(text, "<@"+selfUserID+">") {
		return true
	}
	return strings.Contains(text, "<!here>") ||
		strings.Contains(text, "<!channel>") ||
		strings.Contains(text, "<!everyone>")
}
