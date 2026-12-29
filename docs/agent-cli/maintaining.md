# Checking and releasing

## Things that are easy to break

1. **`slk listen`** (`cmd/slk/agentcmd_listen.go`, `StartWebSocket` in `internal/slack/client.go`). When a channel is quiet, Slack sends nothing at all, so slk sends a websocket ping every 25 seconds and gives up after 60 seconds without a frame. It starts pinging only after the first frame. Otherwise a connection that never says `hello` would be kept alive forever.
   Check: `go test ./internal/slack -run WebSocket` and `go test ./cmd/slk -run Listen`.
2. **Typed links next to Chinese, Japanese or Korean text** (`internal/slack/mrkdwn/cjk_url.go`). A link ends where such text or full-width punctuation begins. This happens after parsing, not in the lexer: changing the lexer breaks bold text.
   Check: `go test ./internal/slack/mrkdwn ./internal/blockkit`.
3. **Bold** (`cmd/slk/agentcmd_text.go`). Agents write `**bold**`, Slack wants `*bold*`. `agentBody` converts it, and adds a space where it touches Chinese text or full-width punctuation.
4. **Inline code next to full-width punctuation** (`internal/slack/mrkdwn/cjk_code.go`). Such punctuation bounds a backtick, and only a backtick. Next to `*`, `_` or `~` it doesn't, on purpose: "（*.go、*.md）", "~/a、~/b" and "li***，" would lose their marks.
   Check: `go test ./internal/slack/mrkdwn`.
5. **Uploads that fail halfway** (`agentUploadMayHavePosted` in `cmd/slk/agentcmd_files.go`). It recognizes the `completing upload: ` prefix of the errors in `internal/slack/upload.go`.
6. **Rate limits.** `postForm` returns both a wait capped at 10 seconds (`retryAfter`) and the one Slack asked for (`advised`). Commands wait for `advised`.
7. **The session store** (`internal/slack/tokenvault*.go`). Each save writes a new keychain item, reads it back, points the file at it, and only then deletes the old one. "Can't read the keychain" and "not signed in" must stay different errors. Never go through `/usr/bin/security`: once it's allowed in, any program can read the session through it. `dropLeakyEnv` stays the first line of `main`.
   Check: `go test ./internal/slack -run Vault`, then the smoke test with a signed build.

## Before a release

Everything under "Build and test" in [AGENTS.md](../../AGENTS.md) has to pass. Then compare the new build with the installed one on the real Slack, before upgrading:

```sh
go build -o /tmp/slk-new ./cmd/slk
codesign --force --sign "Developer ID Application" --identifier com.github.luoxiu.slk --options runtime /tmp/slk-new   # unsigned, it can't read the session in the keychain
scripts/agent-smoke.sh /tmp/slk-new        # a second argument picks the old binary
```

It forces `SLK_SAFE_MODE=1` and runs only commands that read. Exit code 0 means both builds print the same fields. 1 means a field differs or a command failed: fields only the new build has are fine, missing ones are not. 3 means Slack isn't signed in on this computer.

The old binary has to be a signed release too, 0.64.1-agent.7 or later. Earlier ones can't read the keychain.

## Release

Ask the owner every time before pushing to `main`, tagging or releasing.

1. On `main`, with a clean checkout, run `scripts/agent-release.sh v<version>-agent.<N>`. It builds macOS and Linux for arm64 and x86_64, signs the macOS ones, and puts the packages, `checksums.txt` and the Homebrew formula in `dist/<tag>/`. It needs a Mac with the Developer ID certificate. It publishes nothing.
2. Check that the version it prints matches the tag and the commit.
3. Run the commands it prints: tag, push the tag, create the release.
4. **Then update Homebrew**, with the last three commands it prints. Do this after the release is up, or `brew install` fails in between. If it's skipped, people on brew stay on the old version. To change the formula, change `scripts/brew-formula.sh`.
5. Restart any `slk listen` that's running. Until then it's still the old version.
