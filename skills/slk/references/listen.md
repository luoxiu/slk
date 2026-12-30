# Messages as they arrive: `slk listen`

```bash
slk listen
```

It keeps running, connects to the websocket that Slack's web app uses, and prints one line of JSON per event (NDJSON, flushed line by line). New messages usually arrive in about 0.3 seconds (median measured: 0.28), so there's no need to poll.

It doesn't exit on its own. To listen for a while, stop it yourself:

```bash
slk listen > /tmp/slk-events.ndjson & pid=$!
sleep 60; kill $pid          # SIGTERM, exit code 0
```

Events (all have `type` and `at`, the time this computer received it):

- `{"type":"hello","team_id","user_id"}`: connected. Sent after every reconnect too.
- `{"type":"disconnected","error"}`: a connection ended, whether it dropped or never connected. slk reconnects by itself, waiting from 1 second up to 30.
  For one that had connected, `error` is `connection lost: <reason>; last frame <N>s ago`, like `connection lost: connection reset; last frame 12s ago`. N is the seconds since the last frame.
  Reasons: the other side closed it, "closed by the server (close code 1001)"; it was reset, "connection reset"; no frame for 60 seconds (pings and pongs count), "timed out waiting for a frame"; the system gave up because nothing sent was acknowledged, "connection timed out by the system (ETIMEDOUT)"; it ended with no close frame, "EOF without a close frame"; anything else, "read error: …".
  If it ended before `hello`, the text starts with `connection closed before hello` instead, and the rest is the same.
- `{"type":"message", …message object…, "changed": false, "mentions_me": true}`: a new message. `changed` is true when someone edited one (or Slack added a link preview). `mentions_me` means it mentions the current user.
- `{"type":"message_deleted","channel_id","ts"}`
- `{"type":"reaction_added"|"reaction_removed","channel_id","ts","user_id","emoji"}`
- `{"type":"channel_marked","channel_id","ts"}` and `{"type":"thread_marked","channel_id","thread_ts","ts"}`: the user read up to here in another client.

Keep in mind:

- **Nothing is filtered.** You get every message in every channel, DM and group DM the user is in, including replies in threads they aren't part of, and their own messages. Pick out what you need:
  for DMs, `channel_id` starts with `D`; for mentions, check `mentions_me`; for the user's own, `author.user_id` equals the `user_id` in `hello`.
- **Edits that follow each other closely are merged.** The first edit of a message is reported at once. After that you get the newest version when it has been left alone for 10 seconds, or once a minute while the edits keep coming. A bot that writes its answer live is a few lines, not hundreds.
- **Messages sent while disconnected aren't replayed.** At the `hello` after a `disconnected`, catch up with `search messages` or `message list --oldest <ts of the last message before the drop>`.
  Channel history has no thread replies. For followed threads, `thread list --since <ts of the last message before the drop>` finds those with new replies; read each one with `message list --thread-ts`.
  Don't catch up at `disconnected`, since the network is probably still down. The first start works the same way: start `listen`, wait for the first `hello`, then catch up on what came before, so there's no gap between the two.
- Exit codes: 0 for SIGINT or SIGTERM; 2 for an expired session, and the user has to run `slk --add-workspace` again; 1 for local problems, like not being able to write to stdout. Network problems never make it exit; it keeps reconnecting.
  To run it long term, use something that restarts it, like launchd or systemd.
- Messages don't say what kind of conversation they're in (private channels and group DMs both start with `G`). To tell them apart, use `is_mpim` from `slk channel list`, which you can cache.
