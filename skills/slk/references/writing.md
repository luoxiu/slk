# 写：返回什么、正文怎么写、出错怎么办

发之前要用户这一次明确同意，见 [SKILL.md](../SKILL.md)「写」。

## 发、改、删、reaction、附件

- `message send` 返回 `{"ok":true,"channel_id":"C123","ts":"…","permalink":"…"}`。发完把 `permalink` 给用户，他点一下就能看到。
- 带 `--at`/`--in` 的 send 是定时发：消息交给 Slack 排队，到点由 Slack 发，电脑关着也照发；用户自己的 Slack 里「已定时」能看到、能改、能取消。
  返回 `{"ok":true,"scheduled_message":{"id","channel_id","thread_ts","text","date_scheduled","date_created"}}`，没有 `ts` 和 `permalink`（还没发）。把发送时间和 `id` 告诉用户。
  时间必须在将来；不能和 `--attach` 一起用（Slack 只能定时发文字）。
  定时发同样对外可见，只是晚一点，和立即发一样要用户这一次明确同意。
  失败时 stderr 说「may still have been scheduled」，是请求发出去了但没确认结果：先 `slk message scheduled list` 看有没有，别直接重试，不然可能排上两条。
- 正文按 Slack 的 mrkdwn 写，和在 slk 界面里、在 Slack 里打字一样：`*粗体*`、`_斜体_`、`~删除线~`、`` `代码` ``、```` ``` ```` 代码块、`> ` 引用、`- ` 或 `1. ` 列表、换行，链接写 `[文字](https://url)` 或 `<https://url|文字>`。`# 标题` 原样发出去。
  粗体两种写法都认：markdown 的 `**粗体**` 发之前换成 `*粗体*`（行内代码、代码块里的不换），和 Slack MCP 一样写 `**粗体**` 就行。
  `**粗体**` 紧贴着中文或全角标点时，那一边会自动补一个空格，不补 Slack 不认、星号会露出来：`这是**粗体**呢` 发出去是「这是 粗体 呢」，`**背景：**正文` 是「背景： 正文」，粗的是中间那段。
  `*粗体*`、`_斜体_` 不补空格，两边要自己留空格或英文标点：`看 *这里* 吧` 行，`看*这里*吧` 不行，星号会原样发出去；`*背景：* 正文` 行，`*背景：*正文` 不行。
  链接紧挨着中文写没关系，`见：https://x，然后` 只链 `https://x`。
  @ 人写 `<@U…>`（光写名字不会通知到他），频道写 `<#C…|名字>`，`<!here>`。
- 重复加同一个 reaction 会退出码 1、stderr 带 `already_reacted`，意思是已经有了，当成功处理。
- `react`、`edit`、`delete` 返回 `{"ok":true}` 或 `{"ok":true,"channel_id":"…","ts":"…"}`。
- 带 `--attach` 的 send 返回 `{"ok":true,"channel_id","files":[{"id","name","title","permalink"}]}`，没有 `ts`（文件是 Slack 异步并进消息的）。
  附件的正文和 send 一样按 Slack mrkdwn 发，`**粗体**` 也认；链接要写成 `<https://url|文字>`，`[文字](url)` 在附件正文里不转。
  发之前会先检查所有文件都在、能读、不是空的、不超过 1 GB，一个不行就一个都不传。
  传失败时 stderr 会列出已经发出去的文件；说某个文件「may already have been posted」时，它可能已经在会话里了，先 `message list` 看一眼再决定要不要重传，别直接重试。
- `channel mark` 返回 `{"ok":true,"channel_id","ts"}`，标 thread 时多 `thread_ts`；`later` 的写类返回 `{"ok":true,"channel_id","ts"}`，`remind` 多 `date_due`。

## 草稿

建在用户自己 Slack 里的原生草稿：出现在他的草稿列表和对应的输入框里，他检查完自己点发送。只有他看得到，`create` 和 `list` 安全模式不拦，起草不用先问。
`update` 和 `delete` 安全模式会拦（他的草稿列表里也有他自己写的），要改、删先问他，他同意了再去掉安全模式跑那一条。

```bash
slk message draft create C123 "正文"
# 回 thread 的草稿：用 thread 里某条消息的链接当 target，或者带 --thread-ts
slk message draft create "<thread 里某条消息的链接>" "正文"
slk message draft update <草稿 id> "改过的正文"
slk message draft delete <草稿 id>
```

- 正文写法和 `message send` 一样（Slack mrkdwn，`**粗体**` 也认）。`create`、`update` 返回 `{"ok":true,"draft":{...}}`，草稿 id 在 `draft.id`；列出来的 `text` 也是 mrkdwn。
- `update` 只换正文，草稿挂在哪、带的文件不变。已经发了、删了的草稿报 `draft_not_found`。
- 定时消息不让用 `draft update` 改（会丢掉定时），也不让用 `draft delete` 删：要取消就用 `slk message scheduled cancel <id>`，同样先问用户。
- 告诉用户草稿建好了，顺便把正文贴给他看：他不一定马上切到 Slack 去找。

## 定时消息

`message send --at/--in` 排上的、用户自己在 Slack 或 slk 界面里定时的，都是同一种：Slack 网页版那种带发送时间的草稿，到点由 Slack 发。

```bash
slk message scheduled list
slk message scheduled cancel <id>
```

- `list` 只读，安全模式不拦。`cancel` 会让这条不再发出，安全模式拦，要先问用户（可能是他自己排的）。
- `cancel` 返回 `{"ok":true,"id":"…"}`。id 不在队列里（发出去了、被取消了、不存在）报 `scheduled_message_not_found`；是普通草稿报 `not_scheduled`。
- 机器人用 `chat.scheduleMessage` 排的消息不是草稿，这里列不出来。
- 想改正文或时间：先 `cancel`，再按新的正文、时间 `send --at` 一次。
