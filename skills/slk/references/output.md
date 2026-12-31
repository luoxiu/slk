# What the read commands return

## Message object

Every message from `message list`, `message get`, `search messages`, `unreads` and `listen` has this shape. Empty fields are left out:

```json
{
  "ts": "1793932809.791579",
  "thread_ts": "1793932000.000100",
  "reply_count": 3,
  "latest_reply": "1793932900.000200",
  "channel_id": "C123",
  "author": { "user_id": "U1", "bot_id": "B1", "username": "deploy-bot" },
  "content": "rendered text (markdown)",
  "subtype": "bot_message",
  "edited": true,
  "files": [{ "id": "F1", "name": "a.png", "title": "a.png", "mimetype": "image/png" }],
  "reactions": [{ "name": "eyes", "users": ["U1"], "count": 1 }],
  "permalink": "https://example.slack.com/archives/C123/p1793932809791579"
}
```

- `content` is already rendered: links are `[text](url)`, channels are `#name`, `:emoji:` is the character, and blocks and forwarded messages are expanded.
  **Mentions are IDs like `@U…`.** For names, add `--resolve-users` (on `message list`) or run `slk user get <U…>`.
  The author is an ID too. Only a few bot messages have `author.username`; most bots, like people, have just `user_id` (bots also have `bot_id`). Get the name from `referenced_users` or `user get`.
- Text is cut at 4000 characters by default, and ends in `…` when it was. `--max-body-chars -1` doesn't cut, and `--max-body-chars 300` gives a summary.
- A message whose `thread_ts` equals its `ts` is a thread's root. If they differ, it's a reply.
  `latest_reply` is the ts of the thread's newest reply. Only roots have it (`message list` includes it when reading channel history); search results don't.
- `reactions` appears only with `--include-reactions`, and `permalink` only in search results.

## Command by command

- `message list`: `{"messages": [...]}`. With `--resolve-users`, also `"referenced_users": {"U1": {"id","name","real_name"}}`.
- `message get`: `{"message": {...}}`.
- `unreads`: `{"channels": [{"channel_id","channel_name","channel_type","unread_count","mention_count","messages":[...]}], "threads": {"has_unreads": true, "mention_count": 1}}`.
  `channel_type` is `dm`, `mpim`, `channel` or `group` (a private channel). Sorted by `mention_count`, highest first. A conversation whose only news is in a thread isn't listed; `threads` tells you whether there are any.
- `search messages`: `{"messages": [...]}`, each with a `permalink`. Links to thread replies have `?thread_ts=`.
  `--after` and `--before` work like `after:` and `before:` in Slack search, and neither includes the day itself. For today and yesterday, pass `--after` the day before yesterday.
- `thread list`: `{"threads": [{"channel_id","thread_ts","latest_reply","last_read","reply_count"}], "has_more": false}`, newest `latest_reply` first.
  `--since` excludes a reply at exactly that ts and stops there, so after a short gap one request is enough. At most 1000. `has_more` is true when `--limit` or the 1000 cut off threads that matched.
  With `"incomplete": true`, threads the user has already read may be missing: when more than a page (10) are unread, Slack returns only the unread ones first, and read threads newer than those don't show. Unread threads aren't affected. Retrying doesn't help, and it isn't an error.
  Data it can't understand is an error, exit code 1. A thread that gets a new reply which is then deleted, during the few seconds of paging, may be missed. If you can't miss any, list again a few minutes later.
- `channel list`: `{"channels": [{"id","name","is_channel","is_group","is_im","is_mpim","is_private","is_ext_shared","is_pending_ext_shared","user"}], "next_cursor": "…"}`. For a DM, `user` is the other person's ID. `next_cursor` is an empty string when there are no more pages.
  `is_ext_shared` is a channel shared with people outside the company (Slack Connect), and `is_pending_ext_shared` is one waiting for approval. When Slack doesn't say (common for DMs), the field is left out. That means unknown, not false.
- `channel get`: one conversation, with the same fields as in `channel list`, and `num_members`, how many members it has. A public channel the user isn't in works too, by ID or message link; `#name` only finds conversations they're in.
  Group DMs and DMs have it too, and it counts the user and any bots: a DM is 2. An archived channel is often 0. When Slack doesn't say, the field is left out. That means unknown, not 0.
  `channel list` has no `num_members`, because Slack doesn't send it there. Get it only for the conversations you need: each one is a request.
- `user get`: `{"id","name","real_name","display_name","email","is_bot","deleted","is_restricted","is_ultra_restricted","is_stranger","tz","image_72"}`.
  `is_restricted` and `is_ultra_restricted` are guests, and `is_stranger` is someone external through Slack Connect. A username is matched against `name` first, then the display name. If several people share a display name, it fails and lists some of their IDs.
- `--download-files` (on `message get` and `message list`): files go to `~/.cache/slk/downloads/<file ID>/<file name>`, and each file object gets `path` (absolute) and `size`. One that fails gets `download_error`, and the command still succeeds.
  Only files on `https://files.slack.com` up to 200 MB are downloaded. Others get `download_error`; ask the user to open them in Slack.
  A file already downloaded is reused. Open images, PDFs and logs at `path` with whatever tool you read files with.
- `later list`: `{"counts": {"in_progress","archived","completed","total"}, "items": [{"channel_id","channel_name","ts","state","date_saved","date_completed","date_due","message": {...}}]}`.
  `--state` is `in_progress` (default), `archived`, `completed` or `all`. An item whose message can't be fetched (deleted, or no access) has no `message`.
- `message draft list`: `{"drafts": [{"id","text","destinations":[{"channel_id","thread_ts","broadcast"}],"last_updated_ts","date_created","date_scheduled","file_ids"}]}`. `--all` includes sent and deleted ones. Slack stores scheduled messages as drafts too: those have a nonzero `date_scheduled`.
- `message scheduled list`: `{"scheduled_messages": [{"id","channel_id","thread_ts","text","date_scheduled","date_created"}]}`, messages that haven't gone out yet, soonest first. `--limit` is 20 by default. `date_scheduled` is the send time in Unix seconds.
