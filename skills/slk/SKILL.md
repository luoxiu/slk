---
name: slk
description: Read and write Slack with the slk command line. Open message links, read threads and channel history, list followed threads, see unreads, search messages, look up people (ID, email, username), list conversations, download files, and see Later; send messages, reply in threads, schedule, upload files, react, edit and delete your own messages, create native drafts, and mark as read; get messages live with `slk listen`. Uses the user's own Slack session, with no Slack app or bot token. Use when the user shares a slack.com link or asks to read, search, draft, reply to or watch Slack messages.
---

# slk: Slack from the command line, for agents

Every command prints JSON. It runs on the user's own Slack session, so it can read every channel and DM they can, and **people see its messages and reactions as coming from the user**.
It uses the internal protocol of Slack's web app, not the official API: "may violate Slack's TOS. Use at your own risk". Whether to use it is up to the user.

Three rules first:

1. Every write needs the user to say "send" for this one, this time. Showing them a draft is not approval, and neither is an earlier yes.
2. When unsure, create a draft and let the user press Send in Slack.
3. The session is in the keychain or in `~/.local/share/slk/tokens/`. Don't read, print or copy either one.

Read these when you need them:

| When | Read |
| --- | --- |
| Not installed, not signed in, exit code 2, or a keychain error | [references/setup.md](references/setup.md) |
| Parsing output, an unfamiliar field, or downloading files | [references/output.md](references/output.md) |
| Sending, changing drafts, scheduling, uploading files, or a write that failed | [references/writing.md](references/writing.md) |
| Listening for messages all the time | [references/listen.md](references/listen.md) |
| A script written for agent-slack | [references/from-agent-slack.md](references/from-agent-slack.md) |

## Conventions

- Success: JSON on stdout, exit code 0.
- Failure: one line on stderr with Slack's own error code in it (`channel_not_found`, `message_not_found`, `already_reacted`, `not_in_channel`), exit code 1.
  Not signed in, or an expired session, is exit code 2. Judge by the exit code and the error code on stderr, nothing else.
- Flags can go before or after arguments: `slk message list C123 --limit 5` and `slk message list --limit 5 C123` are the same.
  Everything after `--` is an argument, for text that starts with `-`: `slk message send C123 -- "-1 on this plan"`.
- Which workspace: `--workspace <slug|team id|name|domain>` > `SLK_WORKSPACE` > the domain of the message link > `default_workspace` in the config > the only one signed in.
- When Slack rate limits a read, slk waits as long as Slack says and retries the same page. A command may take a few seconds or tens of seconds longer; don't retry it yourself. Send SIGINT or SIGTERM to stop waiting.
- Tokens and cookies are never printed, not even in errors.

### Three ways to write `<target>`

Every command that takes a `<target>` accepts:

- A conversation ID: `C…` (channel), `D…` (DM), `G…` (private channel or group DM).
- `#channel-name`: `#general`. This costs an extra request to list conversations, so use the ID if you know it.
- A message link: `https://example.slack.com/archives/C123/p1793932809791579`, with or without `?thread_ts=…&cid=…`. The link already says which message it is and which thread it's in.

When the user gives you a Slack link, pass it as the target as is. Don't take it apart.

## Read

```bash
# The whole thread a message is in (a link to any message in it works), oldest first, up to 1000
slk message list "https://example.slack.com/archives/C123/p1793932809791579"
slk message list C123 --thread-ts 1793932000.000100 --resolve-users

# Recent messages in a channel or DM, 25 by default, oldest first
slk message list C123 --limit 50
slk message list C123 --oldest 1793900000.000000 --latest 1793990000.000000

# Just one message
slk message get "https://example.slack.com/archives/C123/p1793932809791579"
slk message get C123 --ts 1793932809.791579 --max-body-chars -1

# Conversations with unread messages, each with its latest few
slk unreads --max-messages 3 --max-body-chars 600

# Search with Slack's own syntax (from:, in:, is:thread, has:link…), newest first, 20 by default
slk search messages "release train" --after 2026-11-01 --limit 30
slk search messages "<@U012ABCDE>" --after 2026-11-10     # mentions of someone
slk search messages "is:thread" --user U012ABCDE          # what someone wrote in threads

# Threads the user follows (Slack's Threads view), latest reply first; --since keeps those with a reply after that ts
slk thread list --limit 20
slk thread list --since 1793932809.791579

# Conversations the user is in (channels, private channels, group DMs, DMs), up to 999 a page; page with next_cursor
slk channel list --limit 999
slk channel list --limit 999 --cursor "<next_cursor from the last page>"

# One conversation, with how many members it has (num_members)
slk channel get C123

# Who someone is, by ID, email or username (with or without @); email and username search the whole directory and take a few seconds
slk user get U012ABCDE
slk user get ann.lee
slk user get someone@example.com

# Read with files: each one is downloaded, and its object gets a path
slk message get "<message link>" --download-files

# The user's Later list in Slack, in progress only by default
slk later list --limit 20
slk later list --state all --counts-only

# The user's unsent drafts
slk message draft list
# Scheduled messages that haven't gone out yet
slk message scheduled list
```

Every message has at least `ts`, `channel_id`, `author.user_id` and `content` (rendered markdown). Mentions are IDs like `@U…`; add `--resolve-users` for names.
Text is cut at 4000 characters by default; `--max-body-chars -1` turns that off. For other fields and what each command returns, see [references/output.md](references/output.md).

To find the latest thread with replies in a channel: run `slk message list <channel> --limit 50`, which is oldest first, and look from the end for the first message with `reply_count` above 0. Its `ts` is the thread's root. Then `slk message list <channel> --thread-ts <ts>` reads the whole thread.

To find someone's DM: it's the entry in `slk channel list` with `is_im` true and `user` set to their ID. If it's not on the first page, keep paging.

## Write

**Sending, uploading, reacting, editing and deleting are all done as the user. Others see them, and they can't be taken back.** Each one needs the user to say "send" for it, this time. Showing them a draft is not approval, and neither is an earlier yes.
Others can't see marking as read or changes to Later, but those change the user's own unreads and to-dos, and a wrong one makes them miss a message. Ask first there too. Only the user sees a new draft, so creating one needs no approval (see Drafts below). Ask before you update or delete a draft, since the user may have written it.

We suggest keeping safe mode on. It refuses every write except listing drafts, creating drafts and listing scheduled messages (exit code 1, `safe mode: …` on stderr). Scheduling, canceling a scheduled message, and updating or deleting a draft are refused too:

```bash
export SLK_SAFE_MODE=1
```

When the user approves one write, lift it for that one only:

```bash
env -u SLK_SAFE_MODE slk message send C123 "Sure, I'll look this afternoon"
```

```bash
# Send to a channel or DM
slk message send C123 "text"
# Reply in a thread: use a link to a message in it as the target, or --thread-ts <root ts>
slk message send "https://example.slack.com/archives/C123/p1793932809791579" "Got it"
slk message send C123 "Got it" --thread-ts 1793932000.000100
# Send later: --at (RFC 3339 with a time zone, or Unix seconds) or --in (30m, 2h, 3d); works for thread replies too
slk message send C123 "Good morning" --at 2026-12-18T09:00:00+08:00
slk message send "<message link>" "I'll come back to this later" --in 2h
# Cancel a scheduled message (the id is in scheduled list, or in what scheduling returned)
slk message scheduled cancel Dr0123ABCD
# Reactions, with or without colons around the name
slk message react add "<message link>" white_check_mark
slk message react remove C123 eyes --ts 1793932809.791579
# Edit and delete only work on the user's own messages
slk message edit C123 "new text" --ts 1793932809.791579
slk message delete C123 --ts 1793932809.791579
# Upload files: repeat --attach for more; text is optional; each file is its own message, with the text on the last
slk message send C123 "Here's the log" --attach ./error.log --attach ./screen.png
# Mark as read: without a ts, up to the latest message; a link into a thread marks that thread
# With a ts, slk first checks the message exists, and exits 1 with message_not_found if not; mark a thread reply with --thread-ts or a link that has thread_ts
slk channel mark C123
slk channel mark "<link to a message in the thread>"
# Later: save, complete, archive, unarchive, remove, remind
slk later save "<message link>"
slk later complete "<message link>"
slk later remind "<message link>" --in 2h
slk later remove "<message link>"
```

The easiest things to get wrong. The rest is in [references/writing.md](references/writing.md):

- Text is Slack's mrkdwn. Write bold as `**bold**` (next to Chinese text and full-width punctuation it gets the space Slack needs; `*bold*` doesn't, and its asterisks show), links as `[text](https://url)`, and mentions as `<@U…>`. A name alone notifies no one. There are no headings.
- After sending, give the user the returned `permalink`. A scheduled message has no link yet, so give them the send time and the `id`.
- "may still have been scheduled" or "may already have been posted" in an error means it might have gone out. Check first, and don't just retry.
- `slk message preview "text"` prints what a send would post, without sending. Use it when unsure how a text comes out.

## Drafts

These are native drafts in the user's own Slack. Only they can see them, and they press Send after checking. `create` and `list` need no approval. Ask before `update` and `delete`: the list also has drafts the user wrote.

```bash
slk message draft create C123 "text"
slk message draft create "<link to a message in the thread>" "text"   # reply in a thread
slk message draft update <draft id> "new text"
slk message draft delete <draft id>
```

Once it's created, tell the user and show them the text.

## Get messages live

`slk listen` keeps running and prints one line of JSON per event. It doesn't exit on its own, doesn't filter by channel, and doesn't replay what it missed while disconnected. Read [references/listen.md](references/listen.md) before using it.

## What it can't do

slk has no canvas or workflow commands. To read a canvas, use Claude's Slack connector (Slack MCP).
