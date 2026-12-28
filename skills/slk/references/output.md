# 读命令的输出

## 消息对象

读消息的命令（`message list`、`message get`、`search messages`、`unreads`、`listen`）返回的每条消息都是这个形状，空的字段不出现：

```json
{
  "ts": "1793932809.791579",
  "thread_ts": "1793932000.000100",
  "reply_count": 3,
  "latest_reply": "1793932900.000200",
  "channel_id": "C123",
  "author": { "user_id": "U1", "bot_id": "B1", "username": "deploy-bot" },
  "content": "渲染好的正文（markdown）",
  "subtype": "bot_message",
  "edited": true,
  "files": [{ "id": "F1", "name": "a.png", "title": "a.png", "mimetype": "image/png" }],
  "reactions": [{ "name": "eyes", "users": ["U1"], "count": 1 }],
  "permalink": "https://example.slack.com/archives/C123/p1793932809791579"
}
```

- `content` 已经渲染过：链接是 `[字](url)`，频道是 `#名字`，`:emoji:` 换成了字符，blocks 和转发的消息也展开了。
  **提到的人是 `@U…` 这种 ID**，要名字就加 `--resolve-users`（`message list` 有）或者 `slk user get <U…>`。
  发消息的人也只有 ID：`author.username` 只有少数机器人消息带，大多数机器人和真人一样只有 `user_id`（机器人另带 `bot_id`），名字同样从 `referenced_users` 或 `user get` 拿。
- 正文默认截到 4000 字，截了末尾有 `…`。`--max-body-chars -1` 不截，`--max-body-chars 300` 只要个摘要。
- `thread_ts` 和 `ts` 一样的是 thread 的根；不一样的是 thread 里的回复。
  `latest_reply` 是 thread 最新一条回复的 ts，只有根消息有（`message list` 读频道历史时根上就带着）；搜索结果里没有。
- `reactions` 只在 `--include-reactions` 时有；`permalink` 只在搜索结果里有。

## 各条命令

- `message list`：`{"messages": [...]}`；带 `--resolve-users` 时多一个 `"referenced_users": {"U1": {"id","name","real_name"}}`。
- `message get`：`{"message": {...}}`。
- `unreads`：`{"channels": [{"channel_id","channel_name","channel_type","unread_count","mention_count","messages":[...]}], "threads": {"has_unreads": true, "mention_count": 1}}`。
  `channel_type` 是 `dm`、`mpim`、`channel`、`group`（私有频道）之一，按 `mention_count` 从多到少排。只在 thread 里有新回复的会话不单列，`threads` 告诉你有没有。
- `search messages`：`{"messages": [...]}`，每条带 `permalink`，thread 里的回复的链接带 `?thread_ts=`。
  `--after`、`--before` 照 Slack 搜索的 `after:`、`before:`，都不含当天：要今天和昨天的，`--after` 写前天的日期。
- `thread list`：`{"threads": [{"channel_id","thread_ts","latest_reply","last_read","reply_count"}], "has_more": false}`，按 `latest_reply` 从新到旧。
  `--since` 不含等于它的，翻到它就停，断得不久的话一次请求就够。最多 1000 个；`has_more` 为真是被 `--limit` 或 1000 截断了、还有符合的没给全。
  有 `"incomplete": true` 时，用户已经读过的 thread 可能没列全：没读的超过一页（10 个）时 Slack 只先给没读的，比它们新的读过的看不到。没读的不受影响。重试没用，别当成出错。
  读到看不懂的数据会报错、退出码 1。翻页那几秒里来了新回复又被删掉的 thread 可能漏掉，一个都不能漏就过几分钟再列一次。
- `channel list`：`{"channels": [{"id","name","is_channel","is_group","is_im","is_mpim","is_private","is_ext_shared","is_pending_ext_shared","user"}], "next_cursor": "…"}`。私信的 `user` 是对方的 ID，没有下一页时 `next_cursor` 是空字符串。
  `is_ext_shared` 是跟公司外的人共用的频道（Slack Connect），`is_pending_ext_shared` 是共用还在等批准。Slack 没给时不输出这一格（私信常这样），没有就是不知道，别当成 false。
- `user get`：`{"id","name","real_name","display_name","email","is_bot","deleted","is_restricted","is_ultra_restricted","is_stranger","tz","image_72"}`。
  `is_restricted`、`is_ultra_restricted` 是访客，`is_stranger` 是 Slack Connect 的外部人。账号名先比 `name`，比不上再比显示名，显示名重名时报错并列出几个 ID。
- `--download-files`（`message get`、`message list` 都有）：文件下到 `~/.cache/slk/downloads/<文件 ID>/<文件名>`，文件对象多 `path`（绝对路径）和 `size`；某个没下成写 `download_error`，命令照样成功。
  只下 `https://files.slack.com` 上的文件，超过 200 MB 的不下，这两种都写 `download_error`，让用户在 Slack 里看。
  同一个文件下过就直接用，不重下。图片、PDF、日志拿到 `path` 之后用读文件的工具看。
- `later list`：`{"counts": {"in_progress","archived","completed","total"}, "items": [{"channel_id","channel_name","ts","state","date_saved","date_completed","date_due","message": {...}}]}`。
  `--state` 是 `in_progress`（默认）、`archived`、`completed`、`all`。消息取不到（删了、没权限）时那一项没有 `message`。
- `message draft list`：`{"drafts": [{"id","text","destinations":[{"channel_id","thread_ts","broadcast"}],"last_updated_ts","date_created","date_scheduled","file_ids"}]}`，`--all` 连发过的、删过的一起列。定时消息在 Slack 里也是草稿，`date_scheduled` 不为 0 的就是。
- `message scheduled list`：`{"scheduled_messages": [{"id","channel_id","thread_ts","text","date_scheduled","date_created"}]}`，还没发出去的定时消息，最早要发的在前，`--limit` 默认 20。`date_scheduled` 是发送时间（Unix 秒）。
