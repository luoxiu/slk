# Writing: what comes back, how to format, what to do on errors

The user has to approve each write, this time. See "Write" in [SKILL.md](../SKILL.md).

## Send, edit, delete, react, attach

- `message send` returns `{"ok":true,"channel_id":"C123","ts":"…","permalink":"…"}`. Give the user the `permalink` so they can open the message.
- A send with `--at` or `--in` is scheduled. Slack queues it and sends it on time, even if this computer is off. The user sees it under Scheduled in their own Slack, and can change or cancel it there.
  It returns `{"ok":true,"scheduled_message":{"id","channel_id","thread_ts","text","date_scheduled","date_created"}}`, with no `ts` or `permalink` because it hasn't been sent. Tell the user the send time and the `id`.
  The time must be in the future. It can't be combined with `--attach`, since Slack only schedules text.
  Others will see a scheduled message too, just later. It needs the user's approval, this time, like any send.
  "may still have been scheduled" on stderr means the request went out but the result is unknown. Look in `slk message scheduled list` first. Retrying blindly may schedule it twice.
- Write text in Slack's mrkdwn, as you would type it in Slack: `*bold*`, `_italic_`, `~strikethrough~`, `` `code` ``, ```` ``` ```` code blocks, `> ` quotes, `- ` or `1. ` lists, and line breaks. Links are `[text](https://url)` or `<https://url|text>`. `# Heading` is sent as is.
  Both kinds of bold work: markdown's `**bold**` becomes `*bold*` before sending (but not inside inline code or code blocks). As with Slack MCP, just write `**bold**`.
  Where `**bold**` touches Chinese text or full-width punctuation, slk adds a space on that side. Without one, Slack doesn't see the bold and shows the asterisks: `这是**粗体**呢` is sent as "这是 粗体 呢", and `**背景：**正文` as "背景： 正文", with the middle part in bold.
  So write bold as `**bold**`. `*bold*`, `_italic_` and `~strikethrough~` get no such space, so they need a space or ASCII punctuation on both sides: `看 *这里* 吧` works, `看*这里*吧` and `看 *这里*，好 吧` show the asterisks; `*背景：* 正文` works, `*背景：*正文` doesn't.
  `` `code` `` may touch full-width punctuation: ``改成 `x`，好`` works. Next to Chinese text it needs a space: ``改成`x`吧`` shows the backticks.
  A link right next to Chinese text is fine: `见：https://x，然后` links only `https://x`.
  To check how a text comes out, run `slk message preview "text"`. It sends nothing and needs no sign-in. It returns `{"ok":true,"blocks":[…],"file_comment":"…"}`: `blocks` is what a send, reply, edit, scheduled message or draft posts, `file_comment` what the same text becomes with `--attach`. A `*` or `` ` `` left in a `text` shows as typed. A link that an app shows as a card is an ordinary link here; a send may turn it into a chip with a title.
  Mention people with `<@U…>` (a name alone doesn't notify them), and channels with `<#C…|name>`.
  `<!channel>` notifies everyone in the conversation, `<!here>` only those active now, and `<!everyone>` everyone in the workspace (Slack allows it only in the general channel). A plain `@channel` notifies no one, and neither does any of these between backticks. These reach many people at once, so use one only when the user asked for it.
- Adding a reaction that's already there exits 1 with `already_reacted`. Treat it as success.
- `react`, `edit` and `delete` return `{"ok":true}` or `{"ok":true,"channel_id":"…","ts":"…"}`.
- A send with `--attach` returns `{"ok":true,"channel_id","files":[{"id","name","title","permalink"}]}`. There's no `ts`, because Slack adds files to the message later.
  Text sent with a file is mrkdwn like any send, and `**bold**` and `[text](https://url)` work. There Slack itself reads the marks, so keep a space on both sides of `` `code` `` even next to full-width punctuation.
  Before sending, slk checks that every file exists, can be read, isn't empty and is no more than 1 GB. If one fails, none are uploaded.
  When an upload fails, stderr lists the files that did go out. If it says a file "may already have been posted", it might be in the conversation already: look with `message list` before deciding to upload it again.
- `channel mark` returns `{"ok":true,"channel_id","ts"}`, plus `thread_ts` for a thread. Writes under `later` return `{"ok":true,"channel_id","ts"}`, and `remind` adds `date_due`.

## Drafts

These are native drafts in the user's own Slack. They show up in the user's drafts and in that conversation's message box, and the user presses Send after checking. Only the user can see them, so safe mode allows `create` and `list`, and drafting needs no approval.
Safe mode refuses `update` and `delete`, because the list also has drafts the user wrote. Ask first, then lift safe mode for that one command.

```bash
slk message draft create C123 "text"
# A draft reply in a thread: use a link to a message in it as the target, or --thread-ts
slk message draft create "<link to a message in the thread>" "text"
slk message draft update <draft id> "new text"
slk message draft delete <draft id>
```

- Text works as in `message send` (Slack mrkdwn, and `**bold**` too). `create` and `update` return `{"ok":true,"draft":{...}}`, with the id in `draft.id`. The `text` in lists is mrkdwn too.
- `update` replaces only the text. The draft stays in the same place with the same files. A draft already sent or deleted gives `draft_not_found`.
- Scheduled messages can't be changed with `draft update` (it would lose the schedule) or removed with `draft delete`. To cancel one, use `slk message scheduled cancel <id>`, and ask the user first.
- Tell the user the draft is ready and show them the text. They may not go looking for it in Slack right away.

## Scheduled messages

Ones queued by `message send --at/--in` and ones the user scheduled in Slack are the same thing: the drafts with a send time that Slack's web app uses. Slack sends them when the time comes.

```bash
slk message scheduled list
slk message scheduled cancel <id>
```

- `list` only reads, so safe mode allows it. `cancel` stops the message from going out, so safe mode refuses it. Ask the user first, since they may have scheduled it.
- `cancel` returns `{"ok":true,"id":"…"}`. An id that isn't queued (already sent, canceled, or never existed) gives `scheduled_message_not_found`, and an ordinary draft gives `not_scheduled`.
- Messages a bot queued with `chat.scheduleMessage` aren't drafts, so they aren't listed here.
- To change the text or time, `cancel` it and `send --at` again.
