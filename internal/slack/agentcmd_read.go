package slackclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"

	"github.com/slack-go/slack"
)

// This file holds the Web API reads the headless `slk` commands need
// that the TUI's methods do not cover: a bounded history window, a
// paginated thread, one page of conversations, one page of users, and
// a time-sorted search. Errors keep Slack's error code in their text
// (`thread_not_found`, `channel_not_found`), which callers match on.

// agentRepliesPageSize is conversations.replies' per-page limit.
const agentRepliesPageSize = 200

// ReadHistory returns the messages of a channel between oldest and
// latest (either may be empty; both bounds are excluded unless
// inclusive), newest first, at most limit of them (Slack caps one page
// at 999). With no oldest it is the newest limit messages before latest.
// It is one request; a rate limit fails with a *slack.RateLimitedError,
// so WaitOutRateLimit can wait it out.
func (c *Client) ReadHistory(ctx context.Context, channelID, oldest, latest string, inclusive bool, limit int) ([]slack.Message, error) {
	if limit <= 0 || limit > 999 {
		limit = 999
	}
	resp, err := c.api.GetConversationHistory(&slack.GetConversationHistoryParameters{
		ChannelID: channelID,
		Oldest:    oldest,
		Latest:    latest,
		Inclusive: inclusive,
		Limit:     limit,
	})
	if err != nil {
		return nil, fmt.Errorf("getting history: %w", err)
	}
	return resp.Messages, nil
}

// ReadThread returns the thread that contains ts (the root, or any
// reply in it), root first, following the cursor until the thread ends
// or max messages are read. A thread that does not exist fails with
// Slack's thread_not_found in the error text. Slack may repeat the
// root at the top of every page; each ts is kept once and repeats do
// not count toward max. A rate limit is waited out here, page by page,
// so the pages already read are not asked for again.
func (c *Client) ReadThread(ctx context.Context, channelID, ts string, max int) ([]slack.Message, error) {
	var all []slack.Message
	seen := map[string]bool{}
	cursor := ""
	for {
		limit := agentRepliesPageSize
		// +1 leaves room for a repeated root, so a page always carries
		// at least one new message.
		if max > 0 && max-len(all)+1 < limit {
			limit = max - len(all) + 1
		}
		msgs, hasMore, next, err := c.api.GetConversationReplies(&slack.GetConversationRepliesParameters{
			ChannelID: channelID,
			Timestamp: ts,
			Cursor:    cursor,
			Limit:     limit,
		})
		if err != nil {
			limited, waitErr := WaitOutRateLimit(ctx, err)
			if waitErr != nil {
				return nil, waitErr
			}
			if limited {
				continue
			}
			return nil, fmt.Errorf("getting thread replies: %w", err)
		}
		for _, m := range msgs {
			if seen[m.Timestamp] || (max > 0 && len(all) >= max) {
				continue
			}
			seen[m.Timestamp] = true
			all = append(all, m)
		}
		if !hasMore || next == "" || (max > 0 && len(all) >= max) {
			break
		}
		cursor = next
	}
	return all, nil
}

// ReadThreadMessage returns the message ts of the thread rooted at
// root, or nil when the thread has no such message. It asks Slack for
// just that ts (oldest = latest = ts, inclusive) instead of reading the
// thread, so a late reply is found however long the thread is. Slack
// may put the root first, so the page limit is 2 and the entry is
// picked by its ts; a thread that does not exist fails with
// thread_not_found in the error text.
func (c *Client) ReadThreadMessage(ctx context.Context, channelID, root, ts string) (*slack.Message, error) {
	cursor := ""
	for {
		msgs, hasMore, next, err := c.api.GetConversationReplies(&slack.GetConversationRepliesParameters{
			ChannelID: channelID,
			Timestamp: root,
			Oldest:    ts,
			Latest:    ts,
			Inclusive: true,
			Cursor:    cursor,
			Limit:     2,
		})
		if err != nil {
			return nil, fmt.Errorf("getting thread message: %w", err)
		}
		for i := range msgs {
			if msgs[i].Timestamp == ts {
				return &msgs[i], nil
			}
		}
		if !hasMore || next == "" {
			return nil, nil
		}
		cursor = next
	}
}

// ConversationEntry is one users.conversations item: slack-go's Channel
// with the two Slack Connect flags as pointers, nil when Slack did not
// send them. slack-go's plain bools read a missing flag as false, which
// would call a conversation internal that Slack said nothing about (its
// documented DM objects have neither flag). The fields here shadow the
// embedded ones, which therefore stay false: read these.
type ConversationEntry struct {
	slack.Channel
	IsExtShared        *bool `json:"is_ext_shared"`
	IsPendingExtShared *bool `json:"is_pending_ext_shared"`
}

// ListConversationsPage returns one page of the conversations the user
// is in (users.conversations: public and private channels, group DMs
// and DMs, archived ones left out) and the cursor of the next page,
// "" at the end. It decodes the response itself so a missing Slack
// Connect flag stays missing. A rate limit fails with a
// *slack.RateLimitedError, so WaitOutRateLimit can wait it out.
func (c *Client) ListConversationsPage(ctx context.Context, limit int, cursor string) ([]ConversationEntry, string, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 999 {
		limit = 999
	}
	form := url.Values{
		"types":            {"public_channel,private_channel,mpim,im"},
		"limit":            {strconv.Itoa(limit)},
		"exclude_archived": {"true"},
	}
	if cursor != "" {
		form.Set("cursor", cursor)
	}
	var resp struct {
		Channels []ConversationEntry `json:"channels"`
		Meta     struct {
			NextCursor string `json:"next_cursor"`
		} `json:"response_metadata"`
	}
	if err := c.agentPost(ctx, "users.conversations", form, &resp); err != nil {
		return nil, "", fmt.Errorf("listing conversations: %w", err)
	}
	return resp.Channels, resp.Meta.NextCursor, nil
}

// ReadThreadSubscriptions returns the threads the user is subscribed to
// (Slack's Threads view), newest latest_reply first, at most limit of
// them, and whether there are more it left out. isNew, when not nil,
// keeps only the threads whose latest_reply passes it, which must be a
// "newer than" test: reading stops at the first page that reaches one
// that does not. Rate limits are waited out, page by page.
//
// Unlike ListThreadSubscriptions it never drops a thread quietly: an
// item it cannot read, or a list that is not newest first (which
// stopping early relies on), is an error.
//
// A thread that gets a reply while the pages are read jumps to the top,
// past the pages already read. So after a pass of more than one page
// another one reads from the top down to where that pass started, until
// a pass fits in one page, which Slack answers from one moment.
//
// Known gap: a thread whose new reply arrives while the pages are read
// and is deleted again before the next pass goes back to its old place,
// past where that pass stops, and is left out. Pages are not one
// snapshot, so this cannot be closed here; a caller that must not miss
// a thread lists again a little later.
func (c *Client) ReadThreadSubscriptions(ctx context.Context, limit int, isNew func(latestReply string) bool) (views []ThreadSubscriptionView, more bool, err error) {
	if isNew == nil {
		isNew = func(string) bool { return true }
	}
	type key struct{ channel, thread string }
	found := map[key]ThreadSubscriptionView{} // as last seen
	for top := ""; ; {
		pages, cursor, start := 0, "", ""
		passed := map[key]bool{} // by isNew, in this pass
		for {
			page, err := c.readThreadSubscriptionsPage(ctx, cursor)
			if err != nil {
				limited, waitErr := WaitOutRateLimit(ctx, AgentRateLimited(err))
				if waitErr != nil {
					return nil, false, waitErr
				}
				if limited {
					continue
				}
				return nil, false, err
			}
			pages++
			if page.malformed != nil {
				return nil, false, fmt.Errorf("subscriptions.thread.getView: unreadable root_msg: %w", page.malformed)
			}
			last := cursor
			for _, v := range page.items {
				if v.Subscription.ThreadTS == "" {
					// A root nobody replied to may carry only its ts.
					v.Subscription.ThreadTS = v.RootMessage.Timestamp
				}
				k := key{v.Subscription.ChannelID, v.Subscription.ThreadTS}
				if k.channel == "" || k.thread == "" {
					return nil, false, fmt.Errorf("subscriptions.thread.getView: root_msg without a channel or ts (channel=%q ts=%q)", k.channel, k.thread)
				}
				if v.LatestReply != "" {
					if last != "" && v.LatestReply > last {
						return nil, false, fmt.Errorf("subscriptions.thread.getView: threads are not newest first (latest_reply %s after %s)", v.LatestReply, last)
					}
					last = v.LatestReply
					if start == "" {
						start = last
					}
				}
				if !v.Subscription.Active {
					delete(found, k)
					continue
				}
				found[k] = v
				if isNew(v.LatestReply) {
					passed[k] = true
				}
			}
			if len(passed) > limit {
				more = true
				break
			}
			// Only a real latest_reply is a position in the list.
			if !page.hasMore || (last != "" && (last <= top || !isNew(last))) {
				break
			}
			if last == cursor {
				return nil, false, fmt.Errorf("subscriptions.thread.getView: pagination cursor did not advance (current_ts=%q)", cursor)
			}
			cursor = last
		}
		if pages == 1 {
			break
		}
		top = start
	}
	for _, v := range found {
		if isNew(v.LatestReply) {
			views = append(views, v)
		}
	}
	sort.Slice(views, func(i, j int) bool {
		a, b := views[i], views[j]
		if a.LatestReply != b.LatestReply {
			return a.LatestReply > b.LatestReply
		}
		return a.Subscription.ThreadTS > b.Subscription.ThreadTS
	})
	if len(views) > limit {
		return views[:limit], true, nil
	}
	return views, more, nil
}

// AgentUserProfile is GetUserProfileContext for the agent commands: a
// rate limit's *slack.RateLimitedError carries Slack's own Retry-After,
// not the 10s cap the TUI waits.
func (c *Client) AgentUserProfile(ctx context.Context, userID string) (*UserProfile, error) {
	raw, err := c.postForm(ctx, "users.info", url.Values{"user": {userID}})
	if err != nil {
		return nil, AgentRateLimited(err)
	}
	return decodeUserProfile(raw)
}

// UserListEntry is one users.list member: the fields `slk user get`
// matches an email or a handle on.
type UserListEntry struct {
	ID          string
	Name        string // the account name, which Slack shows as the handle
	DisplayName string
	Email       string
}

// ListUsersPage returns one users.list page of at most limit members
// (Slack's default when 0) from cursor, and the cursor of the next page
// ("" at the end). A rate limit fails with a *slack.RateLimitedError,
// so WaitOutRateLimit can wait it out; a refusal with Slack's error code
// in the text.
func (c *Client) ListUsersPage(ctx context.Context, limit int, cursor string) ([]UserListEntry, string, error) {
	form := url.Values{}
	if limit > 0 {
		form.Set("limit", strconv.Itoa(limit))
	}
	if cursor != "" {
		form.Set("cursor", cursor)
	}
	var resp struct {
		Members []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Profile struct {
				DisplayName string `json:"display_name"`
				Email       string `json:"email"`
			} `json:"profile"`
		} `json:"members"`
		Meta struct {
			NextCursor string `json:"next_cursor"`
		} `json:"response_metadata"`
	}
	if err := c.agentPost(ctx, "users.list", form, &resp); err != nil {
		return nil, "", err
	}
	users := make([]UserListEntry, 0, len(resp.Members))
	for _, m := range resp.Members {
		users = append(users, UserListEntry{ID: m.ID, Name: m.Name, DisplayName: m.Profile.DisplayName, Email: m.Profile.Email})
	}
	return users, resp.Meta.NextCursor, nil
}

// SearchHit is one search.messages match: slack-go's SearchMessage plus
// bot_id, which slack-go does not decode.
type SearchHit struct {
	slack.SearchMessage
	BotID string `json:"bot_id"`
}

// SearchMessagesNewestFirst is a search.messages call sorted by
// timestamp, newest first, instead of by relevance. query is passed
// through as is, so modifiers (from:, after:, ...) work. It decodes the
// response itself so bot_id survives. A rate limit fails with a
// *slack.RateLimitedError, so WaitOutRateLimit can wait it out.
func (c *Client) SearchMessagesNewestFirst(ctx context.Context, query string, count int) ([]SearchHit, error) {
	form := url.Values{"query": {query}, "sort": {"timestamp"}}
	if count > 0 {
		form.Set("count", strconv.Itoa(count))
	}
	raw, err := c.postForm(ctx, "search.messages", form)
	if err != nil {
		var rl *rateLimitError
		if errors.As(err, &rl) {
			return nil, fmt.Errorf("searching messages: %w", asSlackRateLimited(rl))
		}
		return nil, fmt.Errorf("searching messages: %w", err)
	}
	var resp struct {
		OK       bool   `json:"ok"`
		Error    string `json:"error"`
		Messages struct {
			Matches []SearchHit `json:"matches"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("decoding search.messages response: %w", err)
	}
	if !resp.OK {
		code := resp.Error
		if code == "" {
			code = "unknown_error"
		}
		return nil, fmt.Errorf("searching messages: %w", slack.SlackErrorResponse{Err: code})
	}
	return resp.Messages.Matches, nil
}
