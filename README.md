<div align="center">

# slk

**Slack from the command line, for AI agents**

Let Claude Code and other agents read, search, draft and send Slack messages, and hear new ones as they arrive.

[![release](https://img.shields.io/github/v/release/luoxiu/slk?label=release&color=5b3a8c)](https://github.com/luoxiu/slk/releases/latest) ![macOS and Linux](https://img.shields.io/badge/macOS%20%C2%B7%20Linux-444) [![MIT](https://img.shields.io/badge/license-MIT-444)](LICENSE)

[Install](#install) · [Agent skill](#agent-skill) · [What it does](#what-it-does) · [Security](#security) · [Upgrade](#upgrade) · [FAQ](#faq)

<img src="docs/assets/agent-cli/hero.gif" width="840" alt="You ask your agent what Elena is asking. It reads the messages with slk and leaves a reply in your Slack drafts. You look it over and press Send.">

</div>

- **No Slack app to create.** It uses your own session, so an agent can read every channel and DM you can.
- **The agent drafts, you send.** Replies land in your Slack drafts for you to check first.
- **Fast.** Most searches take under a second, and new messages arrive in about 0.3 seconds ([how we measured](docs/agent-cli/benchmark.md)).
- **Comes with a skill** that teaches your agent to use it. Every command prints JSON.

> [!WARNING]
> slk uses the internal API of Slack's web app, not the official one. That may violate Slack's terms of service, so decide for yourself whether to use it.
> Messages and reactions it sends come from you.

## Install

**Have your agent do it.** Send it this:

```text
Read https://raw.githubusercontent.com/luoxiu/slk/main/skills/slk/SKILL.md
and install slk for me, then add its skill: npx skills add luoxiu/slk -g
```

**Or do it yourself**, with Homebrew:

```bash
brew install luoxiu/tap/slk
```

With [mise](https://mise.jdx.dev), run `mise use -g github:luoxiu/slk@latest`. With neither, download the package for your platform from [Releases](https://github.com/luoxiu/slk/releases/latest) and put the `slk` inside it on your PATH.

**Then sign in once**, in your own terminal. macOS will ask for your computer's password:

```bash
slk --add-workspace            # import from the Slack desktop app, which must be signed in
slk --add-workspace --browser  # no desktop app: import from your browser
slk auth test                  # "ok":true means you're set
```

**And give your agent the skill:**

```bash
npx skills add luoxiu/slk -g
```

## Agent skill

With [the skill](skills/slk/SKILL.md), you paste a Slack link or say "what did I miss in #release?", and your agent knows what to run. It tells the agent:

- which command fits what you asked, and how to read what comes back
- to get your OK for every message before sending it, and to leave a draft when unsure
- what to do when you're signed out or Slack returns an error

The command above needs Node.js 22.20 or later, and works with Claude Code, Codex, Cursor and [many more](https://github.com/vercel-labs/skills/blob/main/docs/agents.md). Leave out `-g` to add it to the current project only.

To add it by hand, copy the [skills/slk](skills/slk) folder to where your agent keeps skills. For Claude Code that's `~/.claude/skills/slk`.

## What it does

| To do this | Run |
| --- | --- |
| Read a whole thread | `slk message list "<message link>"` |
| Search messages | `slk search messages "release" --limit 10` |
| See what's unread | `slk unreads` |
| List the threads you follow | `slk thread list` |
| See how many members a channel has | `slk channel get "#general"` |
| Read a message with its files | `slk message get "<message link>" --download-files` |
| Draft a reply to send yourself | `slk message draft create "<message link>" "text"` |
| Send right away | `slk message send C123 "text"` |
| Send later | `slk message send C123 "text" --in 2h` |
| See what you saved for later | `slk later list` |
| Get new messages live, one JSON object per line | `slk listen` |

`slk --help` lists every command. Flags and output are described in [the skill](skills/slk/SKILL.md).

## Security

**Where your session is stored**

| How you installed it | Where | What can read it directly |
| --- | --- | --- |
| macOS, from brew, mise or Releases | The keychain | Only slk |
| Linux, or built from source | Files in `~/.local/share/slk/tokens/` | Any program running as you |

`credential_store` in the output of `slk auth test` tells you which one you have.

**To stop an agent from sending on its own**, set this in its environment:

```bash
export SLK_SAFE_MODE=1
```

Reading and creating drafts still work. Sending, editing, deleting and reacting are refused.

**What this doesn't stop**

- The keychain only keeps your session from being copied. Programs running as you can still call slk to read and write your Slack.
- Safe mode is an environment variable. It stops an agent's mistakes, not one that sets out to remove it.

## Upgrade

```bash
brew update && brew upgrade luoxiu/tap/slk   # installed with brew
mise use -g github:luoxiu/slk@latest         # installed with mise
slk --version
npx skills update slk -g                     # the skill
```

If you downloaded it yourself, get the new version from [Releases](https://github.com/luoxiu/slk/releases/latest) and replace the old `slk`. Each release says what changed.

- Restart `slk listen` after upgrading if you keep it running. Until then it's still the old version.
- Coming from 0.64.1-agent.6 or earlier on macOS, the first command moves your session into the keychain, with no need to sign in again. After that you can't go back to an older version, because it can't read the keychain.

## FAQ

<details>
<summary>macOS says it can't open slk</summary>

This happens when you download the package with a browser. Run `xattr -d com.apple.quarantine <path>/slk` once. Installing with brew or mise avoids it.

</details>

<details>
<summary>Does <code>brew install slk</code> work?</summary>

Use the full name: `brew install luoxiu/tap/slk`. Homebrew itself has no slk, and `gammons/tap/slk` is a different program, the terminal client this one grew out of. If you have the right one, `slk --version` includes `-agent`.

</details>

<details>
<summary>It says <code>keychain is locked</code></summary>

You're probably running it over SSH. Run it in a terminal on that computer's desktop instead. You don't need to sign in again.

</details>

<details>
<summary>My session stopped working</summary>

Exit code 2 means you're not signed in, or the session expired. Run `slk --add-workspace` again.

</details>

<details>
<summary>I have more than one workspace</summary>

Add `--workspace <name>` to each command, or set a default in `~/.config/slk/config.toml`:

```toml
[general]
default_workspace = "your-workspace"
```

`slk --list-workspaces` shows the names, in the SLUG column.

</details>

## Credits

slk began as a fork of [gammons/slk](https://github.com/gammons/slk), a Slack client for the terminal by Grant Ammons and its contributors. The way it signs in and talks to Slack is built on their work. If you want Slack in your terminal, use theirs.

This is an unofficial project, not affiliated with Slack Technologies, LLC or Salesforce, Inc. Slack is a trademark of Slack Technologies, LLC.

[MIT](LICENSE). Code and data from other projects are listed in [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES).
