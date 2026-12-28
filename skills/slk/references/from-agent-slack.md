# 从 agent-slack 换过来

命令名、参数、JSON 字段是照 agent-slack 0.10.2 做的，常用的那部分基本只换程序名：

| agent-slack | slk |
| --- | --- |
| `agent-slack message list/get/send/edit/delete` | 同名，参数一样 |
| `agent-slack message react add/remove` | 同名 |
| `agent-slack unreads`、`search messages`、`channel list`、`user get` | 同名 |
| `agent-slack auth whoami` / `auth test` | `slk auth test` |
| `AGENT_SLACK_SAFE_MODE=1` | `SLK_SAFE_MODE=1`（slk 是直接拒绝，不会改道成草稿；改、删草稿也拒绝） |
| 轮询 | `slk listen` |
| `agent-slack message draft *`、`later *`、`channel mark` | 同名 |
| `message send --attach` | 同名 |
| `message get/list` 自动下载附件 | 加 `--download-files` 才下 |
| `canvas`、workflow | 没有 |
| 定时发送 | `message send --at/--in`、`message scheduled list/cancel` |

几处不一样：

- `content` 里的 `:emoji:` 认得更全（agent-slack 认不出的 `:large_green_circle:` 这类会换成字符）。
- 每条消息都带 `channel_id`，读 thread 时也带。
- 私有频道在 `unreads` 里的 `channel_type` 是 `group`，agent-slack 写的是 `channel`。
- `user get` 多给 `is_restricted`、`is_ultra_restricted`、`is_stranger`。
- 搜索结果里没有 `files`。
- `search messages` 没有 `--channel`：在查询里写 `in:<#C…>` 或 `in:#频道名`（私信也行，`in:<#D…>`）。agent-slack 的 `--channel` 碰到私信其实不过滤。
- `message list` 没有 `--with-reaction`、`--without-reaction`：加 `--include-reactions` 自己筛。
