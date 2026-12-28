# Coming from agent-slack

Command names, flags and JSON fields follow agent-slack 0.10.2. For the common commands, usually only the program's name changes:

| agent-slack | slk |
| --- | --- |
| `agent-slack message list/get/send/edit/delete` | Same names, same flags |
| `agent-slack message react add/remove` | Same |
| `agent-slack unreads`, `search messages`, `channel list`, `user get` | Same |
| `agent-slack auth whoami` / `auth test` | `slk auth test` |
| `AGENT_SLACK_SAFE_MODE=1` | `SLK_SAFE_MODE=1` (slk refuses the write and doesn't turn it into a draft; updating and deleting drafts are refused too) |
| Polling | `slk listen` |
| `agent-slack message draft *`, `later *`, `channel mark` | Same |
| `message send --attach` | Same |
| `message get/list` downloads files by itself | Only with `--download-files` |
| `canvas`, workflow | Not available |
| Scheduled sends | `message send --at/--in`, `message scheduled list/cancel` |

A few differences:

- More `:emoji:` in `content` become characters, including ones agent-slack doesn't know, like `:large_green_circle:`.
- Every message has `channel_id`, in threads too.
- In `unreads`, a private channel's `channel_type` is `group`; agent-slack says `channel`.
- `user get` also returns `is_restricted`, `is_ultra_restricted` and `is_stranger`.
- Search results have no `files`.
- `search messages` has no `--channel`: put `in:<#C…>` or `in:#channel-name` in the query (`in:<#D…>` for DMs). agent-slack's `--channel` doesn't actually filter for DMs.
- `message list` has no `--with-reaction` or `--without-reaction`: add `--include-reactions` and filter yourself.
