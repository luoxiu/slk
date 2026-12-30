# AGENTS.md

For anyone, human or agent, changing the code here.

slk is Slack from the command line, for AI agents. Every command prints JSON and runs on the user's own Slack session. There is no terminal interface.

## Upstream

This code comes from [gammons/slk](https://github.com/gammons/slk), a Slack client for the terminal. We took it at v0.64.1 (`2263fc10`), removed the terminal interface, and no longer merge from it.

It's still worth reading. Upstream talks to the same internal Slack API and keeps adding to it, so **before adding a feature or fixing something Slack changed, check whether upstream already has it**:

```sh
git clone https://github.com/gammons/slk.git /tmp/slk-upstream
cd /tmp/slk-upstream
git log --oneline 2263fc10..HEAD -- internal/slack internal/slackhttp internal/slackdesktop
git grep -n "drafts.update" -- internal docs
```

- `internal/slack` has the API calls, `internal/slackhttp` the browser-like requests, `internal/slackdesktop` the sign-in import.
- `docs/superpowers/specs` has upstream's notes on requests it captured from Slack's web app.
- Code we removed is there too: slash commands, to-dos, presence and Do Not Disturb, custom status, sidebar sections, opening a DM, joining a channel, export to Markdown.

Copy over the part you need and adapt it. Don't merge the branch: it would bring the terminal interface back. Say in the commit message which upstream commit it came from. Upstream is MIT licensed, so keep its copyright line in `LICENSE`.

## Build and test

```sh
go build ./...
go vet ./...
gofmt -l cmd internal     # must print nothing
go test ./... -race
```

Tests use only the standard library and a fake Slack (`cmd/slk/fake_slack_test.go`). They never reach the real one.

## Layout

```
cmd/slk/                 the commands, one agentcmd_*.go per group
  main.go                flags, and the switch that reaches the commands
  agentcmd.go            the command table, targets, workspaces, exit codes
  onboarding*.go         slk --add-workspace
  workspaces.go          picking a workspace and a conversation
internal/slack/          Slack's web API and websocket, the session store
internal/slack/mrkdwn/   text as people type it, to Slack's rich text
internal/blockkit/       Slack's blocks, back to text
internal/slackhttp/      requests that look like the web app's
internal/slackdesktop/   the session of the Slack desktop app
internal/config/         ~/.config/slk/config.toml
skills/slk/              the skill agents read
scripts/                 packaging, the Homebrew formula, the smoke test
docs/agent-cli/          maintaining.md, benchmark.md
```

## Rules

- **Search before you write.** Slack calls belong in `internal/slack`; extend the one that's there.
- **Output is an interface.** Agents and scripts parse the JSON. Adding a field is fine. Renaming or removing one breaks them.
- **Changed what a command does or prints?** Change `skills/slk` in the same commit. What every task needs goes in `SKILL.md`, the rest in `references/`.
- **Copied or ported code from another project?** Add it to `THIRD_PARTY_NOTICES` in the same commit. Libraries in `go.mod` get in by themselves at release.
- **Never print a token or cookie**, not in errors or the debug log either.
- **A new command that writes** has to refuse to run under `SLK_SAFE_MODE=1`.
- **Never test writes on the real Slack.** Use the fake one.
- **Never change the code signing identifier** `com.github.luoxiu.slk`. The keychain recognizes slk by it, and a new one locks people out of their session.

How to check a build against the real Slack, and how to release, is in [docs/agent-cli/maintaining.md](docs/agent-cli/maintaining.md).
