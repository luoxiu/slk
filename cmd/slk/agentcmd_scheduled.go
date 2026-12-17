// This file implements scheduled messages for the agent commands:
// `slk message send ... --at TIME` (or --in) queues a message for Slack
// to send later, `slk message scheduled list` lists the queue and
// `slk message scheduled cancel` takes one off it.
//
// A scheduled message is the web client's kind: a draft with a
// date_scheduled, which Slack sends at that time even with every client
// closed. The requests are upstream's (internal/slack/drafts.go:
// ScheduleDraft, the call behind the TUI's :schedule; ListDrafts;
// DeleteDraft), so a message scheduled here shows in the user's own
// Slack under "Scheduled" and in slk's Drafts list, and one scheduled
// there is listed here. Messages an app scheduled with
// chat.scheduleMessage are not drafts and are not listed.

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	slackclient "github.com/gammons/slk/internal/slack"
)

// agentScheduledMessage is a scheduled message as these commands print
// it. date_scheduled is when Slack sends it, in Unix seconds, as
// `message draft list` prints it.
type agentScheduledMessage struct {
	ID            string `json:"id"`
	ChannelID     string `json:"channel_id"`
	ThreadTS      string `json:"thread_ts,omitempty"`
	Broadcast     bool   `json:"broadcast,omitempty"`
	Text          string `json:"text,omitempty"`
	DateScheduled int64  `json:"date_scheduled"`
	DateCreated   int64  `json:"date_created,omitempty"`
}

func encodeAgentScheduled(d slackclient.Draft) agentScheduledMessage {
	out := agentScheduledMessage{
		ID:            d.ID,
		Text:          strings.TrimSpace(coreDraft("", d).Text),
		DateScheduled: d.DateScheduled,
		DateCreated:   d.DateCreated,
	}
	if len(d.Destinations) > 0 {
		dest := d.Destinations[0]
		out.ChannelID, out.ThreadTS, out.Broadcast = dest.ChannelID, dest.ThreadTS, dest.Broadcast
	}
	return out
}

// isScheduled reports whether d is a message waiting to be sent: a
// schedule, not yet sent or deleted.
func isScheduled(d slackclient.Draft) bool { return d.DateScheduled > 0 && liveDraft(d) }

// agentSchedule is the --at / --in pair `message send` takes.
type agentSchedule struct{ at, in *string }

func (f *agentFlags) schedule() agentSchedule {
	return agentSchedule{
		at: f.String("at", "", "schedule the message for this `time`: RFC 3339 (2026-11-14T09:00:00+08:00) or Unix seconds"),
		in: f.String("in", "", "schedule the message this long from now: `N`m, Nh or Nd"),
	}
}

func (s agentSchedule) set() bool { return *s.at != "" || *s.in != "" }

// due is when the message is to go out, checked to be in the future.
func (s agentSchedule) due(now time.Time) (time.Time, error) {
	secs, err := parseLaterDue(*s.in, *s.at, now)
	if err != nil {
		return time.Time{}, err
	}
	if secs <= now.Unix() {
		return time.Time{}, fmt.Errorf("the time to send at (%s) is not in the future", time.Unix(secs, 0).Format(time.RFC3339))
	}
	return time.Unix(secs, 0), nil
}

// scheduleAgentMessage is `message send` with --at or --in: one
// drafts.create with date_scheduled (ScheduleDraft). A 429 is waited out
// and retried, since Slack made nothing; any other failure is not, since
// a lost answer may still have queued the message.
func scheduleAgentMessage(ctx context.Context, env *agentEnv, client *slackclient.Client, channelID, threadTS, text string, at time.Time) error {
	d, err := agentRetryRateLimit(ctx, func() (slackclient.Draft, error) {
		d, err := client.ScheduleDraft(ctx, slackclient.DraftWrite{ChannelID: channelID, ThreadTS: threadTS, Text: text}, at, false)
		return d, slackclient.AgentRateLimited(err)
	})
	if err != nil {
		if slackclient.DraftRejectionCode(err) == "" && !errors.Is(err, context.Canceled) {
			return fmt.Errorf("%w; the message may still have been scheduled: check 'slk message scheduled list' before retrying", err)
		}
		return err
	}
	return env.writeJSON(struct {
		OK        bool                  `json:"ok"`
		Scheduled agentScheduledMessage `json:"scheduled_message"`
	}{true, encodeAgentScheduled(d)})
}

// runAgentScheduledList is `slk message scheduled list`: the messages
// waiting to be sent, soonest first, at most --limit of them.
func runAgentScheduledList(ctx context.Context, env *agentEnv, args []string) error {
	f := newAgentFlags(env, "message scheduled list")
	workspace := f.workspace()
	limit := f.Int("limit", 20, "return at most `N` scheduled messages")
	if _, err := f.parseExact(args); err != nil {
		return err
	}
	if *limit < 1 {
		return f.usageError("--limit must be at least 1")
	}
	client, err := env.openClient(ctx, *workspace, "")
	if err != nil {
		return err
	}
	drafts, err := listAgentDrafts(ctx, client, true, 0)
	if err != nil {
		return err
	}
	out := struct {
		Scheduled []agentScheduledMessage `json:"scheduled_messages"`
	}{Scheduled: []agentScheduledMessage{}}
	seen := map[string]bool{}
	for _, d := range drafts {
		if isScheduled(d) && !seen[d.ID] {
			seen[d.ID] = true
			out.Scheduled = append(out.Scheduled, encodeAgentScheduled(d))
		}
	}
	slices.SortStableFunc(out.Scheduled, func(a, b agentScheduledMessage) int {
		return cmp.Compare(a.DateScheduled, b.DateScheduled)
	})
	if len(out.Scheduled) > *limit {
		out.Scheduled = out.Scheduled[:*limit]
	}
	return env.writeJSON(out)
}

// runAgentScheduledCancel is `slk message scheduled cancel`: the
// scheduled message is deleted, so it is never sent. Safe mode refuses
// it like any write: the message may be one the user scheduled himself.
func runAgentScheduledCancel(ctx context.Context, env *agentEnv, args []string) error {
	if err := requireWritable(env); err != nil {
		return err
	}
	f := newAgentFlags(env, "message scheduled cancel")
	workspace := f.workspace()
	pos, err := f.parseExact(args, "id")
	if err != nil {
		return err
	}
	if strings.TrimSpace(pos[0]) == "" {
		return f.usageError("<id> is empty")
	}
	client, err := env.openClient(ctx, *workspace, "")
	if err != nil {
		return err
	}
	drafts, err := listAgentDrafts(ctx, client, true, 0)
	if err != nil {
		return err
	}
	d, ok := pickAgentDraft(drafts, pos[0])
	switch {
	case !ok || !liveDraft(d):
		return fmt.Errorf("scheduled_message_not_found: no scheduled message %s; it may have been sent already (see 'slk message scheduled list')", pos[0])
	case d.DateScheduled == 0:
		return fmt.Errorf("not_scheduled: %s is a draft, not a scheduled message (see 'slk message draft delete')", d.ID)
	}
	if err := client.DeleteDraft(ctx, d.ID); err != nil {
		return err
	}
	return env.writeJSON(struct {
		OK bool   `json:"ok"`
		ID string `json:"id"`
	}{true, d.ID})
}
