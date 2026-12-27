# slk 的无界面命令（给 agent 和脚本用）

## 目标

agent-slack 2026-09 之后没再更新，每条命令要好几秒，发一条消息约 25 秒，也不能实时收消息，调用方只能定时轮询。
这个 fork 给 slk 加一组不起界面的子命令，读写都输出 JSON，命令名、参数和字段照 agent-slack 0.10.2 做，换过来基本只换程序名；
再加一个 agent-slack 没有的 `slk listen`，用 slk 已有的那条网页版 websocket 实时推事件，轮询降成断线后的对账。

设计取舍：

- 走用户自己的 Slack 登录态，不建 Slack app、不要 bot token。
- 做成 `slk` 的子命令，不另起一个程序：`cmd/slk` 里的 token 读取、选 workspace、按名字找频道这些函数能直接复用。
- agent 命令永远不弹钥匙串密码框：常驻进程半夜弹一个会把它卡住。只用 `slk --add-workspace` 存下的登录态，不读 Slack 桌面版的钥匙串条目。
  macOS 上带签名的发布版把登录态存在 slk 自己的钥匙串条目里（`internal/slack/tokenvault*.go`），读它之前先关掉弹框，读不到就报错、退出码 1。

## 不改上游

为了以后合 gammons/slk 的更新不冲突，尽量不改上游已有的文件：`cmd/slk/main.go` 的 `switch os.Args[1]` 加一个 case，把下面这些命令词交给 `runAgentCommand(os.Args[1:])`。
其余全是新文件：`cmd/slk/agentcmd*.go`（`package main`），要给 `internal/slack` 加方法就新建 `internal/slack/agentcmd_*.go`。不碰 `internal/ui` 和界面相关的任何东西。
上游已经有的能力（草稿、定时发）直接用上游的，不再自己写一份。实在要改上游文件的地方（现在有几处）列在 `docs/agent-cli/upstream-sync.md`，每周同步时照那份清单查。

命令词：`message`、`thread`、`channel`、`user`、`search`、`unreads`、`listen`、`auth`、`later`。

## 通用约定

- 成功：JSON 写到 stdout，退出码 0。`listen` 是每行一个 JSON（NDJSON），每行写完立刻 flush。
- 失败：一行人话写到 stderr，里面带 Slack 的错误码原文（`channel_not_found`、`already_reacted`、`message_not_found`），退出码 1。
  认证问题（没有 token、`invalid_auth`、`not_authed`、`token_revoked`）退出码 2，提示跑 `slk --add-workspace`。
  调用方只看退出码和 stderr 里的错误码字符串，不解析别的。
- 参数可以写在位置参数前面或后面（`message list C123 --limit 5` 和 `message list --limit 5 C123` 一样）。`--` 之后全是位置参数，用来传以 `-` 开头的正文或 emoji 名。
  Go 的 `flag` 碰到第一个位置参数就停，所以要有一个公共的解析函数，所有命令都用它。
- 读命令撞上 429 就等满 `Retry-After` 说的秒数再试同一页（不封顶；没说或者是 0 等 30 秒），已经翻过的页不重读，等的时候 ctx 取消就停（`agentRetryRateLimit`、`WaitOutRateLimit`）。
- 不打印 token、cookie，日志和报错里也不打。
- `--workspace <slug|team id|名字>` 选 workspace，复用 `selectExportToken` 的规则，默认取环境变量 `SLK_WORKSPACE`。
  都没写时：目标是消息链接，按链接的域名选；再不行用 `config.toml` 里 `[general] default_workspace`（TUI 开场选哪个也看它）；只存了一个 workspace 时用那一个。
  从桌面版导入时会把登着的 workspace 全带进来；写 `default_workspace` 比在每个调用的地方各设环境变量可靠：从 Finder 打开的 app、launchd、hook 拿到的环境各不一样，配置文件只有一份。
- 安全模式：环境变量 `SLK_SAFE_MODE=1` 时，除了建草稿以外的写操作一律拒绝，stderr 写 `safe mode: ...`，退出码 1，在连 Slack 之前：send（含 `--attach` 和定时发）、edit、delete、react、`channel mark`、`later` 的写类子命令、`message draft update`、`message draft delete`、`message scheduled cancel`。
  读操作和 `message draft list`、`message draft create`、`message scheduled list` 不受影响：起草本来就是安全模式要留给 agent 的那条路：起草不用问，其余写入先问。
  改、删草稿照写操作拦：草稿列表里也有用户自己写的，无人值守的 agent 可以加草稿，但不能改、删用户的。
  标记已读和 Later 虽然只有用户自己看得到，但会改掉他的未读和待办，自动跑的 agent 标错了就漏消息，所以照写操作拦。
  建议自动跑的会话里一直开着它，只在用户批过的那一条命令前面 `env -u SLK_SAFE_MODE`。
- 每个命令先 `client.Connect`（一次 `auth.test`），再做事。慢了再说，先量。
- 会话缓存：`auth.test` 的结果（team_id、team、user_id、user、url，不含 token 和 cookie）存在 `$XDG_CACHE_HOME/slk/agent-session/<team_id>.json`（0600），记着 token 文件的大小和修改时间，一致才用，命中就省掉 `auth.test` 那一趟；缺、坏、token 文件变了都回退到 `Connect` 并重写。命中后命令遇到认证错误（退出码 2）就删掉它。`auth test` 和 `listen` 不读缓存，照旧真调 `auth.test`。

### 目标（`<target>`）

所有带 `<target>` 的命令都认三种写法：

- 频道 ID：`C…`、`D…`、`G…`。
- `#频道名`：复用 `resolveExportChannel`。
- 消息链接：`https://<ws>.slack.com/archives/<C>/p<16 位>[?thread_ts=<ts>&cid=<C>]`，用 `slackurl.Parse` 解析，带出 channel、ts 和 thread_ts。
  `slackurl.Parse` 原样带出 `thread_ts`，所以 `parseAgentLink` 再核一次：不像 Slack 的 ts（和 `--thread-ts` 同一个校验 `checkAgentTS` 的格式）就当参数错，退出码 1，不发请求。

### 消息对象

`message list`、`message get`、`search messages`、`unreads`、`listen` 输出的消息都是这一个形状，由一个公共函数从 `slack.Message` 转出来：

```json
{
  "ts": "1793932809.791579",
  "thread_ts": "1793932000.000100",
  "reply_count": 3,
  "latest_reply": "1793932900.000200",
  "channel_id": "C123",
  "author": { "user_id": "U1", "bot_id": "B1", "username": "deploy-bot" },
  "content": "正文",
  "subtype": "bot_message",
  "edited": true,
  "files": [{ "id": "F1", "name": "a.png", "title": "a.png", "mimetype": "image/png" }],
  "reactions": [{ "name": "eyes", "users": ["U1"], "count": 1 }],
  "permalink": "https://example.slack.com/archives/C123/p1793932809791579?thread_ts=…&cid=C123"
}
```

- 空值的字段不输出（`omitempty`），但 `ts`、`author`、`content` 总在。
- `latest_reply` 是 Slack 给的 thread 最新一条回复的 ts，只在根消息上有。
- `content` 照 agent-slack 0.10.2 的 `renderSlackMessageContent` 渲染（`cmd/slk/agentcmd_content.go`），从 agent-slack 换过来后读到的字一样：
  - 先取 blocks（section 的 text、fields 和带链接的按钮，actions 里带链接的按钮，context 的文字，image，rich_text 转成 mrkdwn；header、divider 不出字）和 attachments（转发的消息是一行 `*Forwarded from …*` 加 `> ` 引用的原文；其余是 pretext、带链接的 title、text、fields，都没有才用 fallback），两段之间空一行；都没有才用 `text`。
  - 再转成 markdown：`<url|字>` → `[字](url)`，`<url>` → `url`（只认 http、https），`<#C…|名>` → `#名`，`<@U…|名>` → `@名`，`<@U…>` → `@U…`，`<!here>` 这类 → `@here`，`&lt; &gt; &amp;` 还原，`:shortcode:` 换成 emoji（用 slk 的表；自定义的、不认识的原样留着）。rich_text 里的频道提及没有名字，留成 `<#C…>`，agent-slack 也这样。
  - slack-go 不解码 attachment 的 `is_share`、`message_blocks`、`files` 和嵌套 `attachments`：转发靠 `from_url` 是 Slack 消息链接认出来，引用的是 attachment 的 `text`，转发里带的文件不显示。
  - `referenced_users` 从渲染前的 `text`、blocks、attachments 里找 `<@U…>`。
- `--max-body-chars N` 按字符截断渲染后的 `content`，截了就在后面加 `\n…`（unreads 里是 `\n...`，都照 agent-slack），`-1` 不截，默认 4000。
- `reactions` 只在 `--include-reactions` 时输出；`permalink` 在 search 结果里总有，别处不出。
- `channel_id` 每条消息都有（agent-slack 在 message get 和读频道历史时带，读 thread 时去掉了；这里一律带上）。

## 命令

### `slk message list <target> [--thread-ts TS] [--oldest TS] [--latest TS] [--limit N] [--max-body-chars N] [--resolve-users] [--include-reactions]`

- 有 `--thread-ts`，或 target 是消息链接：读那条消息所在的整个 thread（`conversations.replies`，ts 用链接里的 thread_ts，没有就用消息自己的 ts）。翻页读完，最多 1000 条。
- 否则读频道历史（`conversations.history`），`--oldest`、`--latest` 照 Slack 默认不含边界，`--limit` 默认 25。
- 按 ts 从旧到新排。
- 输出 `{"messages": [...]}`。`--resolve-users` 时多一个 `"referenced_users": {"U1": {"id","name","real_name"}}`，覆盖作者和正文里 `<@U…>` 提到的人。
- thread 不存在：stderr 带 `thread_not_found`，退出码 1。

### `slk message get <target> [--ts TS] [--thread-ts TS] [--max-body-chars N]`

- 取一条消息。target 是链接时 ts 从链接来。有 thread_ts 就从 thread 里找。
- 输出 `{"message": {...}}`。找不到：stderr 带 `message_not_found`，退出码 1。

### `slk message send <target> <text> [--thread-ts TS] [--at TIME | --in DUR]`

- 发消息；target 是消息链接时回到那条消息的 thread 里。`--thread-ts` 不像 ts 就是参数错，不发请求。
- 用 slk 的 `SendMessage` / `SendReply`，正文格式和 slk 界面里发的一样：从上游 0.50 起是 Slack mrkdwn（`*粗*`、`_斜_`、`~删~`），不再是 markdown。
- markdown 的 `**粗**` 也认（2026-12-17 定）：HQ 起草 Slack 的规矩、Ivy 卡上的草稿、Slack MCP 都写 `**粗**`，slk 这条路要是原样露星号，几十个 agent 的习惯和好几份文档都得改，而且只有 slk 跟 MCP 不一样，更容易写错。
  做法只在 fork 的 agentcmd 层：`agentBody`（`cmd/slk/agentcmd_text.go`）在正文交给上游之前把 `**x**` 换成 `*x*`，行内代码和代码块里的不换，上游文件不动；`*x*` 照上游当粗体。
  mrkdwn 只在词的边界认 `*`，所以 `**x**` 紧贴着中文、全角标点（对 mrkdwn 来说都是词的一部分）时，那一边补一个空格。
  send、回 thread、定时发、edit、草稿 create 和 update、附件说明都过它；`TestAgentBodyBoldsInMrkdwn` 拿上游的 `mrkdwn.Convert` 核转出来的确实是粗体。
- 输出 `{"ok": true, "channel_id": "C123", "ts": "…", "permalink": "…"}`，permalink 用 `slackurl.Build` 拼，不多调一次 API。
- 带 `--at`（RFC 3339 或 Unix 秒）或 `--in`（`30m`、`2h`、`3d`，和 `later remind` 同一个解析）就是定时发，见下面「定时消息」。

### `slk message react add|remove <target> <emoji> [--ts TS]`

- 输出 `{"ok": true}`。重复加同一个：Slack 返回 `already_reacted`，原样进 stderr，退出码 1（调用方可以当成功）。

### `slk message edit <target> <text> [--ts TS]`、`slk message delete <target> [--ts TS]`

- 输出 `{"ok": true, "channel_id": "…", "ts": "…"}`。

### `slk unreads [--max-messages N] [--max-body-chars N]`

照 agent-slack 的 unreads 做：

- 一次 `client.counts`（带 `thread_count_by_channel`）列出有未读的频道、群聊、私信。每个会话同时问 `conversations.info`（私信再问一次 `users.info`）和 `conversations.history`（`last_read` 之后最近 `--max-messages` 条，默认 10；没有 `last_read` 就不读消息）。
- 所有会话一起取，同一时刻最多 16 个请求在路上（agent-slack 一次全发，未读多时一下几百个请求，撞 Slack 的限流，也不像浏览器）。限流等过去重试；会话没了、进不去（`channel_not_found` 一类）跳过并在 stderr 写一行；别的错误整条命令失败。
- 读回的消息去掉系统消息：`channel_join`、`channel_leave`、`channel_topic`、`channel_purpose`、`channel_name`、`channel_archive`、`channel_unarchive`，`group_` 开头的同样七种。先按条数取再去掉，所以可能少于 N 条。
- 输出 `{"channels": [{"channel_id","channel_name","channel_type","unread_count","mention_count","messages":[...]}], "threads": {"has_unreads": true, "mention_count": N}}`。
  - `channel_type` 是 `dm`、`mpim`、`channel`、`group` 之一（agent-slack 把私有频道也叫 `channel`）。
  - 私信的 `channel_name`：会话自己有名字就用，没有就用对方的 `display_name`，再没有用 `real_name`，再没有用 `name`；对方查不到写对方的 ID。
  - `unread_count`：Slack 给了 `unread_count_display` 就用它，其次 `unread_count`；都没给（通常如此）就是读回的、去掉系统消息后的条数，Slack 说还有更多时至少 2；没读消息时是 1。
  - 按 `mention_count` 从大到小排，一样多再按 `unread_count`，再一样保持 `client.counts` 的顺序（频道、群聊、私信）。
  - `threads` 只在 Slack 说有 thread 未读时出现。只有 thread 里有新回复的会话不单列，要靠 `search messages is:thread` 和 `listen` 补。

### `slk search messages <query> [--after YYYY-MM-DD] [--before YYYY-MM-DD] [--user U] [--limit N]`

- `--after`、`--before` 拼成 `after:`、`before:`，`--user U` 拼成 `from:<@U>`。按时间倒序（`sort=timestamp`）。`--limit` 默认 20。
- 输出 `{"messages": [...]}`，每条带 `channel_id` 和 Slack 给的 `permalink` 原文：thread 里的回复链接里带 `?thread_ts=`，靠它能找到 thread 的根。

### `slk thread list [--since TS] [--limit N]`

- 用户订阅的 thread，走 `subscriptions.thread.getView`，请求和解析一页跟界面共用 `internal/slack/client.go` 的 `readThreadSubscriptionsPage`，翻页在 `ReadThreadSubscriptions`。
- 输出 `{"threads": [{"channel_id","thread_ts","latest_reply","last_read","reply_count"}], "has_more": false}`，按 `latest_reply` 从新到旧（自己排的，Slack 给的不是这个顺序，见下一条）。没有回复的 thread `latest_reply` 是空字符串。
- Slack 给的顺序（2026-12-24 在 1020 个 thread 上量的）：比 `current_ts` 旧的里面，没读的全排在前，读过的在后，两段各自从新到旧，一页最多 10 个（`limit` 写多大都一样）。所以没读的不能当位置，游标和停不停都看这一页最后一个读过的。
- 一整页都是没读的时，比这一页最后一个新的读过的 thread 看不到，大多数换什么参数都要不到，输出里多一个 `"incomplete": true`（平时没有这一格）。顺序和上面说的对不上、或者一页里都没有 `latest_reply` 时也标它，不报错：重试拿到的还是同一页。
- `--since` 只留 `latest_reply` 严格大于它的，翻到读过的里面有不大于它的那一页就停。没有 `latest_reply` 的 thread 不算位置，不拿来判断停不停，也不当游标。
- 翻页途中来了新回复的 thread 会排到最前，后面的页就看不到它。所以翻了不止一页时，再从第一页读到这一遍开始时最新的那个 `latest_reply` 为止，直到有一遍只用一页（一页是同一时刻的），同一个 thread 以后读到的为准。
  还剩一种漏法：翻页途中来的那条新回复，在补读之前又被删了，这个 thread 退回原来的位置，补读停在它前面。多页拿不到同一时刻的快照，这里去不干净；一个都不能漏的，过几分钟再列一次。
- 宁可报错也不少给：有一条解析不了、缺频道或 ts，就退出码 1。界面那边照旧跳过。
- `--limit` 默认和上限都是 1000。`has_more` 为真当且仅当还有符合 `--since` 的没给出来：多读一项来判断，正好读完不算。

### `slk channel list [--limit N] [--cursor C]`

- 一页 `users.conversations`，类型是公开频道、私有频道、群聊、私信，不含已归档的。`--limit` 默认 200。
- 输出 `{"channels": [{"id","name","is_channel","is_group","is_im","is_mpim","is_private","user"}], "next_cursor": ""}`。几个 `is_*` 一律输出布尔值，不省略。`user` 只有私信有，是对方的 ID。

### `slk user get <U…|邮箱|@账号名>`

- 用户 ID（`U` 或 `W` 开头、后面至少 8 位大写字母或数字，真实 ID 都至少 9 位）直接 `users.info`；`WANGLI` 这种全大写的账号名不算 ID。
  邮箱和账号名（带不带 `@` 都行）在 `users.list` 里找（每页 500 条翻到底）：邮箱比 `profile.email`；账号名先比 `name`（不分大小写，找到就停），没有再比 `display_name`，只有一个才用，几个重名就报错列出 ID。找到后再 `users.info`，输出和按 ID 查一样。
  翻 `users.list` 遇到限流等过去重试那一页（和别的列表命令一样）；Slack 给了一个已经翻过的 cursor 就停下报错，不当成「找不到」。
  不用 `users.lookupByEmail`：2026-11-13 实测浏览器会话的 token 调它回 `not_allowed_token_type`。
- 输出 `{"id","name","real_name","display_name","email","is_bot","deleted","is_restricted","is_ultra_restricted","is_stranger","tz","image_72"}`。布尔值不省略。找不到：stderr 带 `user_not_found`。

### 草稿：`slk message draft list|create|update|delete`

Slack 原生草稿，会出现在用户自己 Slack 客户端的草稿列表和对应输入框里，只有他自己看得到。**`list` 和 `create` 不受安全模式拦，`update` 和 `delete` 受拦**（见通用约定）。
走 Slack 网页版的 `drafts.*` 接口，请求用上游的（`internal/slack/drafts.go`，slk 界面的草稿同步也用它，形状照网页版抓包 `docs/superpowers/specs/2026-11-25-slack-drafts-captures/`）；
上游没有的两样在 `internal/slack/agentcmd_drafts.go`：`ListAllDrafts`（`--all`）和 `UpdateDraftText`（改任意一条草稿的正文）。

- `draft list [--limit N] [--all]`：上游的 `ListDrafts`（`is_active=true`，每页 25，按 `next_ts` 翻页，最多 40 页），`--all` 是同样翻页但不带 `is_active`。`--limit` 默认 20，翻完再截。
  输出 `{"drafts": [{"id","text","destinations":[{"channel_id","thread_ts","broadcast"}],"last_updated_ts","date_created","date_scheduled","file_ids"}]}`，
  空字段省略。`text` 和界面里从草稿恢复到输入框的是同一份（`coreDraft` → `messages.EditSource`），是 mrkdwn。
- `draft create <target> <text> [--thread-ts TS] [--broadcast]`：上游的 `CreateDraft`（`drafts.create`，`is_from_composer=false`，`attachments=[]`，`file_ids=[]`，新 `client_msg_id`）。target 是消息链接时草稿挂在那条消息的 thread 上。
  正文用 `mrkdwn.Convert` 转成 rich_text block（和 `message send` 一样）。频道的 destination 是 `[{"channel_id"}]`，thread 的是 `[{"channel_id","thread_ts","broadcast"}]`，和网页版一样。
  会话已经有挂着的草稿时 Slack 拒 `attached_draft_exists`，原样报出来。
  `--broadcast` 只在有 thread 时有意义，没有 thread 时报错。输出 `{"ok": true, "draft": {...同 list...}}`。
- `update` 和 `delete` 按 ID 找草稿：先在活着的草稿里找，找不到再翻全部草稿，只为分清「已经发了或删了」和「没有这条」。全部里找到的条目要是没发没删，照样用。
- `draft update <draft-id> <text>`：`UpdateDraftText`，就是上游的 `updateDraftForm` 再把三样放回去：这条草稿自己的 `file_ids`、`is_from_composer`，还有 destination 不止一个或没有时的 destinations。
  这样「另存为草稿」的那种、带文件的那种改完还是原样（上游的 `UpdateDraft` 只管输入框挂着的草稿，会写成 `is_from_composer=false`、`file_ids=[]`）。
  destinations 只回传 `channel_id`、`thread_ts`、`broadcast`：私信草稿 `drafts.list` 里还带 `user_ids`，两样一起传 `drafts.update` 会拒（`both_user_ids_and_channel_id_provided_in_destination`，2026-11-13）。
  `client_last_updated_ts` 是现在的 Unix 毫秒，照网页版（抓包里是最后一次本地编辑的时间）。
  找不到、已经发了或删了：stderr 带 `draft_not_found`，退出码 1。定时草稿（`date_scheduled>0`）拒绝改：`drafts.update` 不带定时，改了会把定时冲掉。输出同 create。
- `draft delete <draft-id>`：上游的 `DeleteDraft`。输出 `{"ok": true, "id": "…"}`。
  找不到、已经发了或删了：同 update，`draft_not_found`。定时草稿拒绝删，报错指向 `message scheduled cancel`：删了等于取消发送，要说清楚是在取消。
- 遇到 429 等 `Retry-After` 再试（`slackclient.AgentRateLimited` 把上游返回的 429 换成 `WaitOutRateLimit` 认的错误）。

### 定时消息：`message send --at|--in`、`slk message scheduled list|cancel`

用上游 0.64（#613）的定时发：网页版那种带 `date_scheduled` 的草稿，到点由 Slack 发，用户的 Slack 里「已定时」能看到。界面里的 `:schedule` 走的也是它。

- `message send <target> <text> --at TIME`（或 `--in DUR`）：上游的 `ScheduleDraft`（`drafts.create`，`is_from_composer=true`，`date_scheduled=<Unix 秒>`）。
  时间必须在将来，不能和 `--attach` 一起用，都在连 Slack 之前报参数错。受安全模式拦（和 send 一样）。
  `ScheduleDraft` 只认回来的草稿和请求对得上（id、时间、destination 都一致）的结果；对不上、断线这类说不清有没有排上的错误不重试，stderr 加一句先 `scheduled list` 看看再说。Slack 明确拒绝（`DraftRejectedError`）的原样报。429 等一下再试（Slack 什么都没建）。
  输出 `{"ok": true, "scheduled_message": {"id","channel_id","thread_ts","broadcast","text","date_scheduled","date_created"}}`，空字段省略。
- `message scheduled list [--limit N]`：活着的草稿里 `date_scheduled>0` 的，按 `date_scheduled` 从早到晚，`--limit` 默认 20。只读，不受安全模式拦。
  输出 `{"scheduled_messages": [ ...同上... ]}`，没有就是空数组。机器人用 `chat.scheduleMessage` 排的不是草稿，列不出来。
- `message scheduled cancel <id>`：在活着的草稿里找这个 id，是定时的才 `DeleteDraft`。受安全模式拦（可能是他自己排的）。
  找不到或已经发了：`scheduled_message_not_found`；是普通草稿：`not_scheduled`（指向 `draft delete`）。都是退出码 1，不发删除请求。输出 `{"ok": true, "id": "…"}`。
- 改定时消息的正文或时间不做：先 cancel 再 send --at。

### Later：`slk later list|save|complete|archive|reopen|remove|remind`

Slack 的「稍后」（Later）。走网页版的 `saved.*` 接口。`list` 是读；其余子命令改他的待办，受安全模式拦。

- `later list [--state in_progress|archived|completed|all] [--limit N] [--max-body-chars N] [--counts-only]`：`saved.list` 翻页（每页 50），只要 `item_type=message`，按 state 过滤，取前 `--limit`（默认 20）条。
  每条再取会话名（同 unreads 的规则）和那条消息本身：**thread 里的回复也要取得到**（走 `ReadThreadMessage` 那条路，agent-slack 只查 `conversations.history`，存的是 thread 回复时取不到）。取不到的消息就不带 `message` 字段，不让整条命令失败。
  输出 `{"counts": {"in_progress","archived","completed","total"}, "items": [{"channel_id","channel_name","ts","state","date_saved","date_completed","date_due","message": {...消息对象...}}]}`。
  没有 `next_cursor`：命令一直翻页到凑够 `--limit` 条，Slack 最后一页的 cursor 接不上输出停下的地方。
  `--counts-only` 只给 `counts`。
- `later save <target> [--ts TS]`：`saved.add`（`item_id=频道`、`item_type=message`、`ts`）。
- `later complete|archive|reopen <target> [--ts TS]`：`saved.update` 的 `mark` 分别是 `completed`、`archived`；reopen 照 agent-slack 0.10.2 先发 `uncompleted` 再发 `unarchived`，有一个被接受就算成功。
  `saved.update` 用 multipart 发：agent-slack PR #76 记的是用 form 发时 Slack 回 ok、却悄悄忽略 `mark` 和 `date_due`。正因为错了也回 ok，只有在 Slack 的 Later 页签里看结果才算验过。
- `later remove <target> [--ts TS]`：`saved.delete`。
- `later remind <target> [--ts TS] (--in 30m|2h|3d | --at <RFC3339 或 Unix 秒>)`：`saved.update` 带 `date_due`。两个都不给或都给报错。`--in` 只认整数加 m、h、d（agent-slack 认的 tomorrow、星期几没做）。
- 写类子命令输出 `{"ok": true, "channel_id", "ts"}`，remind 多一个 `"date_due"`。

### 标记已读：`slk channel mark <target> [--ts TS] [--thread-ts TS]`

受安全模式拦：只改他自己的已读位置，但标错了他会漏看消息。

- 没有 thread：`conversations.mark` 到 `--ts`（target 是链接时用链接的 ts）；都没给就标到这个会话最新一条（`conversations.history limit=1`）。
- 有 thread（`--thread-ts`，或链接带 `thread_ts`）：`subscriptions.thread.mark`（slk 的 `MarkThread`），ts 规则同上，「最新一条」取 thread 的最后一条回复。
- 给了 ts（`--ts` 或链接）就先核对那条消息在不在，再标：没有 thread 时用 `conversations.history`（`oldest=latest=ts`、`inclusive`、`limit=1`），有 thread 时用 `ReadThreadMessage`。
  取不到：stderr 带 `message_not_found`，退出码 1，不标。标会话时那条要是 thread 里的回复（`thread_ts` 不等于 ts，又不是同时发到频道的 `thread_broadcast`），拒绝，提示改用 `--thread-ts`（或带 `thread_ts` 的链接）：那是 thread 的已读位置，不是会话的。
- 输出 `{"ok": true, "channel_id", "ts"}`，thread 时多 `"thread_ts"`。

### 上传：`slk message send <target> [text] --attach <path> [--attach <path> …]`

- `--attach` 可以写多次。有 `--attach` 时 text 可以省略，有 text 就作为 initial comment 挂在**最后一个**文件上（`UploadFile` 的注释说一次 share 里的文件 Slack 会并成一条消息，顺序上传的不行）。
- 用 slk 的 `UploadFile`（`files.getUploadURLExternal` → PUT → `files.completeUploadExternal`），回 thread 的规则和 send 一样。
- 先检查所有路径都是能读的普通文件，再开始传，一个不行整条命令不传。单个文件上限 1 GB（Slack 的上限），超了报错。
- 受安全模式拦（别人看得到）。
- 输出 `{"ok": true, "channel_id", "thread_ts"?, "files": [{"id","name","title","permalink"}]}`。拿不到消息的 ts（上传是异步并进消息的），所以没有 `ts`。
  permalink 是传完之后每个文件再调一次 `files.info` 拿的；这一步失败命令照样成功（文件已经发出去了，报失败会招来重发），只是那个文件没有 permalink，stderr 写一行。
- 每个文件单独成一条消息（`UploadFile` 一次只传一个），说明文字挂在最后一个上。说明文字和 send 的正文一样是 Slack mrkdwn（`**粗**` 经 `agentBody` 换成 `*粗*`），原样作 `initial_comment`。
- 空文件也拒绝（slack-go 不收 0 字节，不先拦就会一批传到一半才失败）。1 GB 按十进制算。传到一半失败：退出码 1，stderr 列出已经发出去的文件。
  `files.completeUploadExternal`（把文件发进会话的那一步）出错、又不是 Slack 明确拒绝（slack-go 的 `SlackErrorResponse`）时，比如 5xx、连接断了、回了 ok 却没带文件，
  Slack 可能已经发出去了：stderr 说「第 i 个文件可能已经发出去了，重试前先看一下会话」，不说「什么都没传」。之前的两步出错和 Slack 明确拒绝，那个文件没发出去。
  `UploadFile` 只在 slack-go 的错误文字里标出是哪一步，`TestAgentSendAttachCompleteFailureMayHavePosted` 钉住这两处文字，升级 slack-go 改了它会失败。

### 下载附件：`message get` 和 `message list` 加 `--download-files`

- 给了这个参数，就把输出里每条消息的每个文件下载到本地，文件对象上多一个 `"path"`（绝对路径）；某个下载失败就写 `"download_error"`，命令照样成功。
- 下载目录 `$XDG_CACHE_HOME/slk/downloads/<文件 ID>/<文件名>`（`~/.cache/slk/downloads/…`），文件名用 Slack 的 `name`（保留扩展名），没有才用 `title`，照 `filedl` 的 `sanitizeName` 清洗、不许带路径；文件 ID 只许大写字母和数字。
  同一个文件 ID 目录里已经有文件就直接用，不再下（agent 反复读同一个 thread 不会堆一堆副本）。先下进隐藏的临时目录，下完整个改名过去，缓存里不会有下了一半的文件。
  `filedl` 整个下载限时 60 秒、先读进内存，大文件可能超时，结果写进 `download_error`。
- 用 slk 的 `filedl.Downloader` 和 `slackhttp.AuthResolver`（带 cookie 认证、认得出 Slack 返回登录页的失败），URL 用 `url_private_download`，没有就 `url_private`。
- 只下 `https://files.slack.com` 上的 URL（scheme 是 https、host 正好是 `files.slack.com`）。文件对象的 URL 来自消息，应用发的文件 URL 可以指向任何地方；别的一律写 `download_error`，不发请求。
- 按 Slack 给的 `size` 设上限 200 MB（十进制），超了写 `download_error`（太大，请在 Slack 里下），不发请求：`filedl` 先把整个文件读进内存。
  这两条在查缓存之前，所以缓存里有没有，输出都一样。`size` 不准或没给时这条拦不住，`filedl` 照样整个读进内存。
- 文件对象（消息对象里的 `files`）为此多带 `"size"`；不给 `--download-files` 时形状不变。

### `slk auth test`

- 只调一次 `auth.test`，不弹钥匙串。输出 `{"ok": true, "team_id","team","user_id","user","url","credential_store"}`，最后一个是登录态存在哪：`keychain` 或 `file`。没有 token 或 token 失效时退出码 2。

### `slk listen`

常驻，连 slk 已有的那条网页版 websocket（`Client.StartWebSocket`），收到事件就往 stdout 写一行 JSON。断线自动重连，退避从 1 秒翻倍到 30 秒，一条连接稳定连满一分钟才把退避清零。
没有直接用 slk 的 `ConnectionManager`：它永不停止（token 失效也一直重试）、丢掉断线原因、每次握手成功就清零退避（服务器连上就挂断时会每秒重拨一次）。机器睡眠唤醒后主动断开重连，和界面一样。

怎么结束：

- 退出码 0：SIGINT、SIGTERM。关掉连接，最多等 2 秒，不再补一行 `disconnected`。
- 退出码 2：token 失效。任何一次没等到 Slack `hello` 的连接，都再跑一次 `auth.test`；返回 `invalid_auth`、`not_authed`、`token_revoked`、`token_expired`、`account_inactive` 就退出。
- 退出码 1：stdout 写不进去；启动时本地配置有问题；握手或第一次 `auth.test` 卡了 3 分钟还没回来（库里这一步没有超时，卡住的连接没法重试，只能退出让 launchd 重启）。
- 网络问题不退出，一直重试。

连上之后 90 秒还没等到 `hello`，就关掉这条连接，写一行 `disconnected`（`error` 是「no hello within 1m30s」），照常 `auth.test`、退避、重连。
Slack 不发 ping，安静时什么都不发，所以库里收到第一帧数据之后每 25 秒自己发一个 WebSocket ping，回来的 pong 会续上 60 秒的读超时。
第一帧数据没到就不发，连上后一直没动静的连接照旧 60 秒断。剩下一种是有别的帧、就是不发 `hello`，否则永远挂着，`listen` 一声不吭；这 90 秒只有 `hello` 能停，pong 续不了。
90 秒比读超时长，所以完全没动静的连接还是先被读超时结束；比握手的 3 分钟短，因为这种连接关得掉、能重拨，不用退出。

`disconnected` 的 `error` 和 stderr 那一行写出去之前都过一遍脱敏：去掉 URL 的查询串（`?` 起到空格或引号为止），`xox[a-z]-…` 形状的 token 和 cookie 换成 `[redacted]`。
websocket 的 URL 在查询串里带着 token，gorilla/websocket 解析不了这个 URL 时会把它原样写进错误。

已知限制：握手被拒（HTTP 401/403）时 `StartWebSocket` 把响应丢了，看不到状态码，只能靠上面那次 `auth.test` 判断。

连上之后断的，`error` 是「connection lost: <原因>; last frame <N>s ago」，没等到 `hello` 的开头换成「connection closed before hello」。
读循环把错误和最后一帧的时间记进 `wsTrace`，`Client.WebSocketEndReason` 归成几类：对方关的是「closed by the server (close code 1001)」，被重置是「connection reset」，60 秒没收到任何帧（ping、pong 也算帧）是「timed out waiting for a frame」，系统自己判定超时（发出去的数据或保活一直没人应答）是「connection timed out by the system (ETIMEDOUT)」，没有关闭帧就断了是「EOF without a close frame」，其余是「read error: …」。
网络错误的原文带两头的 IP 和端口，所以只取分类或最里层那句；关闭帧里对方写的文字也不带。

给调用方：在 `disconnected` 之后的那个 `hello` 上补一次轮询，不要在 `disconnected` 那一刻补，那时多半还断着网，补了也白补。断着的时候 `disconnected` 最多每 30 秒出一行。

事件（每行一个，都带 `"type"` 和 `"at"`，`at` 是 RFC 3339 的本机收到时间）：

- `{"type":"hello","team_id","user_id"}`：每次连上（包括重连）。
- `{"type":"disconnected","error"}`：每一次连接尝试结束时一行，连上又断的、没拨通的、没等到 `hello` 就断的都算，所以它一定在下一个 `hello` 之前。调用方看到它，就知道这段时间可能漏了事件。
- `{"type":"message", ...消息对象..., "changed": false, "mentions_me": true}`：新消息和改过的消息（`changed` 为真）。`mentions_me` 用 `mention.InText`。`edited` 是消息对象里的字段，为假时不输出。
- `{"type":"message_deleted","channel_id","ts"}`
- `{"type":"reaction_added"|"reaction_removed","channel_id","ts","user_id","emoji"}`
- `{"type":"channel_marked","channel_id","ts"}`、`{"type":"thread_marked","channel_id","thread_ts","ts"}`：他在别的客户端读了。

打字、在线状态、自定义 emoji 这类不输出。不过滤频道，过滤交给调用方。

## 不做

canvas、workflow、SQLite 缓存、edge 缓存。等真用到再加。

## 验证

- 单元测试：`package main` 白盒，用 `cmd/slk/bootstrap_adapters_test.go` 里的假 Slack（`newFakeSlack`、`newTestClient`），每个命令测输出形状和错误码；
  测安全模式拦写、参数前后都能写、`--`、三种 target；`listen` 拿真实帧喂 `dispatchWebSocketEvent` 测输出行，测断线时先出 `disconnected` 再出 `hello`。
- 真实 workspace（要他先跑一次 `slk --add-workspace`，会弹一次钥匙串）：
  - 同一组输入下，8 个只读命令的输出拿去和 agent-slack 逐字段对比；
  - 两边各跑 10 次取中位数，比耗时；
  - `listen` 挂着，对照轮询的结果，看新消息几秒到；
  - 发消息只往他自己的私信里发一条，他点头再发。
- 提交前：`go build ./...`、`go vet ./...`、`go test ./cmd/slk/... ./internal/slack/... -race`、`gofmt -l .` 为空。
