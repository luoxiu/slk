# 实时收消息：`slk listen`

```bash
slk listen
```

常驻进程，连上 Slack 网页版用的那条 websocket，收到事件就往 stdout 写一行 JSON（NDJSON，每行立刻 flush）。新消息一般 0.3 秒左右就到（实测中位数 0.28 秒），不用轮询。

它不会自己退出。只想听一会儿看看，自己负责停掉它：

```bash
slk listen > /tmp/slk-events.ndjson & pid=$!
sleep 60; kill $pid          # SIGTERM，退出码 0
```

事件（都带 `type` 和 `at`，`at` 是本机收到的时间）：

- `{"type":"hello","team_id","user_id"}`：连上了，包括每次重连。
- `{"type":"disconnected","error"}`：一次连接结束（断线、没连上都算），之后会自己重连，退避从 1 秒涨到 30 秒。
  连上过又断的，`error` 是 `connection lost: <原因>; last frame <N>s ago`，比如 `connection lost: connection reset; last frame 12s ago`；N 是断的时候离最后一帧多少秒。
  原因：对方关的是「closed by the server (close code 1001)」，被重置是「connection reset」，60 秒没收到任何帧（ping、pong 也算帧）是「timed out waiting for a frame」，系统自己判定超时（发出去的数据或保活一直没人应答）是「connection timed out by the system (ETIMEDOUT)」，没有关闭帧就断了是「EOF without a close frame」，其余是「read error: …」。
  还没等到 `hello` 就断的，开头换成 `connection closed before hello`，后面一样。
- `{"type":"message", …消息对象…, "changed": false, "mentions_me": true}`：新消息；`changed` 为真是有人改了一条消息。`mentions_me` 是这条点了当前用户的名。
- `{"type":"message_deleted","channel_id","ts"}`
- `{"type":"reaction_added"|"reaction_removed","channel_id","ts","user_id","emoji"}`
- `{"type":"channel_marked","channel_id","ts"}`、`{"type":"thread_marked","channel_id","thread_ts","ts"}`：用户在别的客户端读到了这里。

要点：

- **不过滤。** 用户所在的所有频道、私信、群聊的消息都会来，包括他没参与的 thread 里的回复，也包括他自己发的。要什么自己挑：
  私信看 `channel_id` 是不是 `D` 开头，点名看 `mentions_me`，他自己发的看 `author.user_id` 是不是 `hello` 里的 `user_id`。
- **断线期间的消息不会补发。** 看到 `disconnected` 之后的那个 `hello`，用 `search messages` 或 `message list --oldest <断线前最后一条的 ts>` 补读一次。
  频道历史里没有 thread 里的回复，订阅的 thread 用 `thread list --since <断线前最后一条的 ts>` 找出有新回复的，再逐个 `message list --thread-ts` 读。
  不要在 `disconnected` 那一刻补，那时多半还断着网。第一次启动也一样：先起 `listen`，等到第一个 `hello` 再补读启动之前漏掉的，这样补读和监听之间没有空档。
- 退出码：0 是收到 SIGINT、SIGTERM；2 是 token 失效，要用户重新 `slk --add-workspace`；1 是 stdout 写不进去这类本地问题。网络问题不退出，一直重连。
  要长期跑就交给 launchd、systemd 这类会自动拉起的东西。
- 消息里没有会话类型（私有频道和群聊都是 `G` 开头），要区分就用 `slk channel list` 的 `is_mpim`，结果可以缓存。
