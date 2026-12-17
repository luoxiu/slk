package slackclient

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

// This file is what `slk message draft` and `slk message scheduled`
// (cmd/slk/agentcmd_drafts.go, agentcmd_scheduled.go) need from Slack's
// drafts API beyond upstream's drafts.go, which they otherwise use as
// is: ListDrafts, CreateDraft, DeleteDraft and ScheduleDraft.
//
// Two things are here. ListAllDrafts lists sent and deleted drafts too
// (`draft list --all`), with upstream's paging. UpdateDraftText updates
// a draft slk did not make: upstream's UpdateDraft writes the attached
// draft of the composer (is_from_composer=false, no files, one
// destination), and an agent may update any draft the user has, a
// "Save as draft" one or one with files among them.

// ListAllDrafts is ListDrafts with sent and deleted drafts included
// (drafts.list without is_active).
func (c *Client) ListAllDrafts(ctx context.Context) ([]Draft, error) {
	return c.listDrafts(ctx, false)
}

// UpdateDraftText replaces the text of draft d (as ListDrafts returned
// it) and keeps the rest: its destinations, its files and whether it is
// a composer draft. The form is upstream's updateDraftForm, which
// already carries a single destination as the web client writes it;
// files and is_from_composer are put back, and so are destinations when
// there is not exactly one. A destination goes back as channel_id,
// thread_ts and broadcast only: drafts.list adds a DM's user_ids, and
// drafts.update refuses a destination with both
// (both_user_ids_and_channel_id_provided_in_destination, 2026-11-13).
// client_last_updated_ts is now, in unix ms, as the web client sends the
// time of its last local edit (drafts_update_autosave.json).
func (c *Client) UpdateDraftText(ctx context.Context, d Draft, text string) (Draft, error) {
	w := DraftWrite{Text: text, Edited: time.Now()}
	if len(d.Destinations) == 1 {
		dest := d.Destinations[0]
		w.ChannelID, w.ThreadTS, w.Broadcast = dest.ChannelID, dest.ThreadTS, dest.Broadcast
	}
	form, err := updateDraftForm(d.ID, w)
	if err != nil {
		return Draft{}, err
	}
	if len(d.Destinations) != 1 {
		dests := make([]DraftDestination, 0, len(d.Destinations))
		for _, dest := range d.Destinations {
			dests = append(dests, DraftDestination{ChannelID: dest.ChannelID, ThreadTS: dest.ThreadTS, Broadcast: dest.Broadcast})
		}
		destJSON, err := marshalUnescaped(dests)
		if err != nil {
			return Draft{}, err
		}
		form.Set("destinations", destJSON)
	}
	files := d.FileIDs
	if files == nil {
		files = []string{}
	}
	fileJSON, err := json.Marshal(files)
	if err != nil {
		return Draft{}, err
	}
	form.Set("file_ids", string(fileJSON))
	form.Set("is_from_composer", strconv.FormatBool(d.IsFromComposer))
	return c.draftCall(ctx, "drafts.update", draftReason, form)
}

// AgentRateLimited returns err with a 429 from postForm as the
// *slack.RateLimitedError WaitOutRateLimit waits out, for upstream's
// calls (drafts.*), which return postForm's error as it is. Any other
// error, and nil, comes back unchanged.
func AgentRateLimited(err error) error {
	var rl *rateLimitError
	if errors.As(err, &rl) {
		return asSlackRateLimited(rl)
	}
	return err
}
