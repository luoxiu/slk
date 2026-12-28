# slk and agent-slack, timed

Same computer, same Slack workspace, same commands and flags. The two tools took turns (agent-slack first in one round, slk first in the next), and the figures are medians.

- When: the morning of 2026-11-13, on an office network.
- Computer: a MacBook with Apple M5.
- Versions: agent-slack 0.10.2, slk 0.34.0-agent.1.
- Runs: 9 for simple reads, 5 for `unreads` and searches. `listen` ran for 10 minutes.
- Timing: from starting the process to its exit, including startup, checking the session, asking Slack, and printing JSON.

## Results

- Search is 6 to 23 times faster. agent-slack takes 5 to 16 seconds, slk under 1.
- Sending a message takes slk 1 second, and agent-slack about 25.
- Reading a thread, reading one message and looking up a person are 3 to 6 times faster.
- Channel history and listing conversations are slightly faster. `unreads` is the same.
- New messages: `slk listen` gets them in about 0.3 seconds. agent-slack can only poll, so it depends on how often you ask.

## Reading

| Command | agent-slack | slk | Faster by |
| --- | ---: | ---: | ---: |
| Startup (`--version`) | 203 ms | 10 ms | 20× |
| `user get` | 4.36 s | 0.75 s | 5.8× |
| `message list`, latest 20 in a channel | 1.13 s | 0.93 s | 1.2× |
| `message list`, a whole thread | 2.93 s | 0.81 s | 3.6× |
| `message get` | 4.17 s | 1.32 s | 3.2× |
| `channel list`, 200 | 1.18 s | 0.98 s | 1.2× |
| `unreads` | 2.62 s | 2.67 s | Same |
| `search messages`, mentions of me | 5.05 s | 0.82 s | 6.1× |
| `search messages`, DMs to me | 5.31 s | 0.67 s | 7.9× |
| `search messages`, `from:me` | 15.81 s | 0.80 s | 19.8× |
| `search messages`, threads I replied in | 12.68 s | 0.55 s | 23× |

## Writing

| Action | agent-slack | slk |
| --- | ---: | ---: |
| Send a message | about 25 s | 0.98 s |
| Add a reaction | not measured | 0.50 s |
| Edit a message | not measured | 0.53 s |
| Delete a message | not measured | 0.53 s |

The slk figures are from doing each once in my own DM. The 25 seconds for agent-slack is what we had noted while using it before, not measured again here: every send is a real message.

## New messages

| | agent-slack | slk |
| --- | --- | --- |
| How it finds out | Runs `unreads` and a few searches on a timer | `slk listen` keeps running, and Slack pushes to it over the web app's websocket |
| How soon | The polling interval plus the time a round takes. Polling every 30 seconds, a round of four searches and `unreads` takes over 15 seconds, so a new message shows up after 30 seconds or more on average | Median 0.28 s from sending to arriving, 90% within 0.46 s, 0.70 s at worst (40 messages in 10 minutes, by the timestamp Slack gives each message, so clock differences are included) |
| Lost connection | Doesn't apply | Reconnects by itself. Messages from the gap aren't replayed; catch up with a search |

## Why it's faster

Two things we measured:

- slk is a single compiled Go program that starts in 10 ms. agent-slack is a Node script that takes about 200 ms just to start.
- slk remembers the result of checking the session (Slack's `auth.test`) and doesn't check again until the token changes. That saves a round trip on every command.

We didn't look into why agent-slack's searches take 5 to 16 seconds.

## Reading these numbers

- Network speed varies a lot, and the same command can differ several times over between runs. Nine runs of agent-slack's `user get` went from 0.8 to 5.3 seconds. The evening before, the medians were 1.0 s for agent-slack and 0.54 s for slk. The ratios are more reliable than the times.
- The two tools took turns over the same period, so good and bad network moments hit both.

<details>
<summary>Every run, in milliseconds</summary>

| Command | agent-slack | slk |
| --- | --- | --- |
| Startup | 212, 170, 173, 188, 192, 203, 407, 464, 388 | 9, 9, 10, 9, 11, 10, 22, 23, 18 |
| `user get` | 1761, 797, 1058, 1444, 4360, 5337, 4948, 4569, 4848 | 1483, 471, 684, 571, 1614, 967, 1488, 749, 728 |
| `message list`, channel | 3870, 4071, 1128, 1082, 1554, 1327, 832, 996, 1091 | 1388, 1194, 925, 1008, 869, 633, 526, 522, 1093 |
| `message list`, thread | 1799, 1189, 1109, 1806, 2927, 8731, 5532, 4770, 3584 | 2453, 808, 796, 804, 1072, 895, 535, 584, 1093 |
| `message get` | 8018, 5404, 4173, 4377, 3813, 4990, 4087, 4035, 3893 | 2317, 2285, 2419, 1859, 1237, 1321, 713, 501, 580 |
| `channel list` | 4417, 1177, 1064, 1183, 1171, 2113, 1531, 1154, 1478 | 675, 1072, 836, 978, 785, 1023, 1225, 957, 1052 |
| `unreads` | 2459, 2622, 2553, 3160, 2785 | 3843, 3066, 2650, 2594, 2668 |
| Search: mentions of me | 5051, 5974, 4980, 4811, 6258 | 1059, 1027, 489, 513, 824 |
| Search: DMs to me | 4731, 4725, 5514, 6047, 5308 | 564, 671, 940, 1438, 655 |
| Search: `from:me` | 13199, 12839, 15807, 17510, 17842 | 1356, 730, 797, 915, 786 |
| Search: threads I replied in | 27184, 20356, 12684, 12473, 12545 | 1185, 995, 511, 526, 546 |

</details>
