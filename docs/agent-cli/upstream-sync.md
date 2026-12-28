# 维护：验证、发版、从上游拿东西

luoxiu/slk 是 gammons/slk 的 fork，多出来的只有 agent 用的 JSON 命令（`slk message …`、`slk unreads`、`slk listen` 这些）和它们的文档。

**平时不跟上游**：上游做的是终端界面，改动多，这里只用自己加的命令。Slack 改了接口、命令坏了，先在这里修；真要上游的某个修复，再照「一轮怎么跑」合一次。
只是改了东西要发版，直接看「怎么验」和「发版」。

第一次照这套合是 2026-12-17，把 fork 从 0.34 合到上游 0.64（`f03e6f36`），一次合进 329 个提交。

## 用 merge，不 rebase

fork 自己的提交几乎全是新文件，和上游重叠的只有几处（见下面「常冲突的几块」）。
merge 每轮只解一次冲突，fork 的提交和已经发过的 `v0.34.0-agent.N` tag 都留在 main 的历史里不变；
rebase 每轮都要把 fork 的提交在新上游上重放一遍，SHA 全变，发过的 tag 就指向不在 main 上的提交了。

## 一轮怎么跑

```sh
git remote get-url upstream 2>/dev/null || git remote add upstream https://github.com/gammons/slk.git
git fetch origin && git fetch upstream --tags

# 上游没新提交就停，这一轮没事做
git log --oneline origin/main..upstream/main | wc -l

git switch -c sync/upstream-$(date +%Y-%m-%d) origin/main
git merge --no-ff upstream/main
```

有冲突就照下一节解。解完、改完编译错，按「怎么验」的测试全跑一遍，过了再提交、推分支：

```sh
git commit   # merge 提交，说明里写上游合到哪个版本、解了哪些冲突、改了哪些上游测试、agent 命令的行为有没有变
git push -u origin HEAD
```

再跑「怎么验」最后那段真 Slack 冒烟。测试和冒烟都过了，问过 Quentin，再把这个分支快进进 main，接着照「发版」发版：

```sh
git push origin HEAD:main   # 只能快进；被拒说明 main 这期间动过，先 merge origin/main、再验一遍
```

解不动（比如上游把某块整个重写了，不确定 fork 的行为怎么保住）就 `git merge --abort`，说清卡在哪个文件、为什么，不硬合。

最后核一遍 fork 相对上游多出来的东西，应该只有下面这些：

```sh
git diff --stat upstream/main HEAD
```

| 文件 | 是什么 |
| --- | --- |
| `cmd/slk/agentcmd*.go`、`internal/slack/agentcmd*.go` | agent 命令，全是 fork 自己的文件，上游不碰 |
| `scripts/agent-release.sh`、`scripts/brew-formula.sh`、`scripts/agent-smoke.sh` | 打 agent 版本的包、生成 Homebrew 的 formula、拿真 Slack 比新旧两版，见「发版」「怎么验」 |
| `internal/slack/tokenvault*.go`，`auth.go`、`cmd/slk/cleanenv.go`，`cmd/slk/main.go`、`onboarding.go` 里几行，`wiki/Setup.md` 一句 | 登录态存进钥匙串，见第 9 条 |
| `cmd/slk/main.go` | 3 处插入，见下面第 1 条 |
| `internal/slack/client.go` | 读循环记断线原因、每 25 秒自己发 WebSocket ping、订阅 thread 的一页拆成 `readThreadSubscriptionsPage`、429 多存一个 `advised`，见第 8 条 |
| `internal/slack/drafts.go` | `listDrafts` 多一个 `activeOnly` 参数，见第 3 条 |
| `internal/slack/mrkdwn/cjk_url.go`、`cjk_url_test.go`，`parser.go` 里 3 行 | 中文旁边的 URL，见第 4 条 |
| `internal/slack/mrkdwn/convert_test.go`、`internal/ui/messages/blockkit/richtext_mrkdwn_user_test.go` | 改了上游 3 个测试用例的期望，见第 4 条 |
| `README.md`、`skills/slk/`、`docs/agent-cli/`、`docs/assets/agent-cli/`、`docs/superpowers/specs/2026-11-12-agent-cli-design.md` | 文档 |

多出别的文件，就是这一轮合的时候带进了不该有的改动，先查清楚再推。

## 常冲突的几块

1. `cmd/slk/main.go`。fork 在这里只加了 3 处：
   - 子命令 switch 里一行 `case "message", "thread", "channel", … "later": os.Exit(runAgentCommand(os.Args[1:]))`；
   - 读配置之前调 `refuseTUI`（没终端、或者第一个词不认识时打印 agent 用法，不进 TUI）；
   - `printHelp` 末尾调 `printAgentCommands`。

   上游常改这个 switch 和 help 文本（0.64 加了 `--open`、`--matrix`）。
   合的时候保留上游的所有分支，`refuseTUI` 要放在上游那些不需要终端的分支（`--open`、`--version`、`export` 这类）之后。
   上游删过 `golang.org/x/term` 的 import，报 `undefined: term` 就把它加回来。
   验：`go test ./cmd/slk -run 'Help|Usage|RefuseTUI'`。

2. `slk listen` 实现了上游的 `slackclient.EventHandler` 接口（`cmd/slk/agentcmd_listen.go` 里的 `listenSession`）。
   上游加事件就会给这个接口加方法、改签名（0.64 加了 `OnViewUpdated`、`OnStarChanged`，改了 `OnViewOpened`）。
   编译报 `does not implement slackclient.EventHandler` 时，照上游的签名补一个空方法；只有 agent 要收的事件才写实现。

3. 草稿和定时消息。上游 0.49 起有一整套 drafts API（`internal/slack/drafts.go`），agent 的 `message draft …` 和 `message scheduled …` 都建在它上面，不再有自己的一份。
   fork 对上游只改了一处：`ListDrafts` 拆出 `listDrafts(ctx, activeOnly)`，`--all` 要列已经发掉、删掉的草稿。
   `internal/slack/agentcmd_drafts.go` 用了上游的几个小写函数：`listDrafts`、`updateDraftForm`、`draftCall`、`draftReason`，
   上游改名或者改参数，编译会报出来，跟着改这一个文件就行。**不要为了绕开编译错误把类型和请求再抄一份回 fork**，2026-12-17 刚把重复的那份删掉。
   定时消息就是带 `date_scheduled` 的草稿（`ScheduleDraft`），跟 Slack 网页版一样；上游要是改成 `chat.scheduleMessage`，`agentcmd_scheduled.go` 要重写。
   验：`go test ./cmd/slk -run 'Draft|Schedul'`，这些测试对着假 Slack 核请求的每个字段。

4. mrkdwn（`internal/slack/mrkdwn/`）。上游 0.50 把发消息的输入换成 Slack mrkdwn，用 parser combinator 重写了一遍。
   fork 要守住的行为：**打出来的 URL 碰到中文、日文、韩文字符或者全角标点就结束**，「能看到：https://x.com/a，谢谢」只把 `https://x.com/a` 变成链接。
   上游自己的 49c011f7 本来就是这样，后来重写时退回去了。fork 的做法全在 `cjk_url.go`：上游的裸链接解析器照常解析，
   解出来的链接里有中日韩字符、全角标点（`isSoloRune`），就在那里切开，前后变回普通文字（`cutAtSoloRunes`）。
   上游文件只动了 `parser.go` 的 3 行，都标了 `fork: cjk_url.go`：`sectionElement` 里两处给 `bareLinkEmail`、`bareLinkURL` 套上 `cutAtSoloRunes`，`TypesAsBareUrl` 多一个 `!hasSoloRune(url)`。
   lexer 一个字没改，所以粗体、斜体这些规则和上游完全一样。别把这件事挪回 lexer 里做：2026-12-17 试过，一改分词，`*粗体*：说明` 这类上游会加粗的就不加粗了。
   另外改了上游 3 个测试用例的期望（用例旁边有 `Fork:` 注释）：
   - `convert_test.go` 里 "followed by CJK text"、"followed by full-width paren"；
   - `richtext_mrkdwn_user_test.go` 里 `ftp://x.example/日本.txt`。

   上游改了 `parser.go` 的 `sectionElement` 或者裸链接解析器的名字，照新名字把那 3 行补回去。
   验：`go test ./internal/slack/mrkdwn/ ./internal/ui/messages/... ./internal/ui/compose/`，`TestConvert_URLNextToCJK` 和 `TestConvert_SoloRunesKeepUpstreamBold` 必须过。

5. 带附件发消息。`cmd/slk/agentcmd_files.go` 的 `agentUploadMayHavePosted` 判断「上传失败时消息可能已经发出去」，靠的是上游 `internal/slack/upload.go` 报错里的 `completing upload: ` 前缀。
   上游改了这句报错，`TestAgentSendAttachCompleteFailureMayHavePosted` 会挂，跟着改前缀。

6. 发消息的正文格式。上游 composer 的输入从 0.50 起是 Slack mrkdwn（`*粗*`，`**` 不是粗体）。
   agent 都按 markdown 写 `**粗**`，所以 fork 在 agentcmd 层（`cmd/slk/agentcmd_text.go` 的 `agentBody`）把正文、草稿正文、附件说明里的 `**x**` 换成 `*x*` 再交给上游，
   代码里的不换，紧贴中文的那一边补一个空格，上游文件不动。
   `TestAgentBodyBoldsInMrkdwn` 拿上游的 `mrkdwn.Convert` 核转出来的确实是粗体：上游改了粗体的边界规则或者又换了输入格式，它会挂。
   挂了就改 `agentBody`，`skills/slk/SKILL.md` 的「正文格式」一节和设计文档一起改；agent 看得见的变化 PR 里要写出来。

7. `AGENTS.md`、CI、`.goreleaser.yaml`、`Makefile`：fork 不改，冲突一律取上游的。`README.md` 反过来，一律取 fork 的：它只讲命令行，不讲终端界面。

8. `internal/slack/client.go`。fork 改了四块，用它们的代码在 `internal/slack/agentcmd_listen.go`、`agentcmd_read.go`、`agentcmd_post.go`：
   - `StartWebSocket` 里记断线原因：`Client` 多一个 `wsTrace` 字段，建连接时 `newWSTrace()`，pong、ping 处理函数和读到消息的地方各调一次 `trace.frame()`，`ReadMessage` 报错的分支调一次 `trace.end(err)`。
     上游重写读循环就把这几行补回去：凡是续读超时的地方都要 `trace.frame()`。
   - `StartWebSocket` 里收到第一帧数据之后，每 25 秒发一个 WebSocket ping（`WriteControl`，拿 `wsMu`）。上游的注释说 Slack 约每 30 秒发一次 ping，实测不发：
     频道安静时 Slack 什么都不发，60 秒读超时一到就误判断线。Slack 回 pong，`PongHandler` 续上读超时；连 pong 都没有才算断。
     第一帧（正常是 `hello`）没到之前不发：不然一直不说 `hello` 的连接会被 pong 永远续下去，界面那边没有等 `hello` 的计时器，只能靠读超时断。
     发 ping 的 goroutine 只写自己那条 `conn`，读循环一结束（`readerDone`）就停。两个时长是包变量 `wsReadTimeout`、`wsPingInterval`，只为测试能调短。
     上游重写这一段就把它补回去；上游自己加了心跳就用上游的，删掉这份。
   - `ListThreadSubscriptions` 里请求和解析一页的部分拆成 `readThreadSubscriptionsPage`，`slk thread list`（`ReadThreadSubscriptions`）也用它。上游改了请求或解析，改进这个函数里，不要给 agent 命令另抄一份。
     翻页的循环两边各写各的，因为要求不一样：界面的照上游（429 最多重试 3 次、1000 条封顶、解析不了的跳过），agent 的宁可报错也不少给。
     `ThreadSubscriptionView` 多了 `LatestReply`、`ReplyCount`。
   - `postForm` 的 429 除了封顶 10 秒的 `retryAfter`，多存一个没封顶的 `advised`。agent 命令经 `asSlackRateLimited` 用 `advised`，界面照旧用 `retryAfter`。

   验：`go test ./internal/slack -run 'WebSocketEndReason|WebSocketQuiet|WebSocketUnanswered|WebSocketNoData|ThreadSubscriptions|AgentRateLimit'`、`go test ./cmd/slk -run 'ThreadList|Listen'`。

9. 登录态存进钥匙串。做法全在 `internal/slack/tokenvault*.go`；上游的 `auth.go` 里动了 `Token`（多一个 `Vault`）、`NewTokenStore`、`Save`、`Load`、`List`、`Delete`，
   `main.go` 里 `tokenStore.List()` 报错时直接退出、不进登录向导（钥匙串锁着不等于没登录），`onboarding.go` 里只提示一句。
   上游改了 `TokenStore`，守住两条：每次存都新建一个条目、读回来对上了，文件才指过去，最后删旧条目；读不到和没登录要分得开。
   `main` 第一行的 `dropLeakyEnv`（`cmd/slk/cleanenv.go`）要留在最前面：签名版带着 `GODEBUG`、`SSL_CERT_FILE` 起来会把 cookie 打进日志或交给假证书的代理。
   上游自己做了钥匙串就用上游的，但要先确认它不经 `/usr/bin/security` 存取：放行了它，别的程序也能借它读。
   验：`go test ./internal/slack -run Vault`，再拿签过名的包跑冒烟。

## 怎么验

和 CI 一样，全过才推：

```sh
go build ./...
go vet ./...
gofmt -l .                       # 必须没有输出
go test ./... -race
go build -tags goolm,sqlite_fts5 ./...
go vet -tags goolm,sqlite_fts5 ./...
go test -tags goolm,sqlite_fts5 ./... -race
golangci-lint run                # 装了就跑，v2.14.0
```

写操作（发消息、定时发、建草稿、改草稿、删草稿、Later）只在测试里对假 Slack 验，**不对真 Slack 发**：
`go test ./cmd/slk -run 'Agent|Draft|Schedul|Later|Listen|Unreads'`。

对真 Slack 只跑只读命令，拿这一轮刚编出来的二进制和机器上装的那个比，`scripts/agent-smoke.sh` 一条命令跑完。要在升级之前跑：旧版默认是 PATH 上的 `slk`。

```sh
go build -o /tmp/slk-sync ./cmd/slk
codesign --force --sign "Developer ID Application" --identifier com.github.luoxiu.slk --options runtime /tmp/slk-sync   # 不签读不了钥匙串里的登录态
scripts/agent-smoke.sh /tmp/slk-sync        # 第二个参数可以指定旧版二进制
```

旧版也要是签名的发布版（0.64.1-agent.7 起）。登录态一进钥匙串，更早的版本就读不到，会报 `not_authed`，也退不回去：要退只能用旧版重新 `slk --add-workspace`。

它强制 `SLK_SAFE_MODE=1`，两版各跑一遍 Ivy（quentin-hq 里读 Slack 的程序）用的只读命令：
`auth test`、`channel list --limit 999 [--cursor]`、`message list <频道> --max-body-chars -1 --resolve-users`、同一句加 `--thread-ts`、`message list <频道> --include-reactions --resolve-users --max-body-chars 400`、`message get <频道> --ts`、`user get`，
再加 `unreads`、`thread list --limit 20`、`message draft list`、`message scheduled list`、`later list`。频道、ts、用户 id 从这台 `channel list`、`message list` 的结果里现取。
每条的两份输出 `jq -S` 后比，报「一样」「只字段一样」（值变了，多半是两次之间来了新消息、计数动了）「字段不同」（列出只有一边有的字段路径）；
`listen` 两版同时跑 25 秒，按事件类型比键。输出都留在它最后打印的目录里。

退出码 0 是全部一样或只字段一样，算过。1 是有字段不同、一边失败或不出 JSON：只在新版多出字段、旧版的字段一个没少，是上游加了东西，agent 照样能读，也算过；
旧版有、新版没有的字段，或者一边失败，不算过，查清楚再往下。
3 是这台没登录 Slack：home0 就是这样，这一段在 as0 上跑（home0 推完分支，as0 拉这个分支编出二进制再跑），不要为了冒烟去 `--add-workspace`。
`channel mark` 会改已读状态，`draft create` 在安全模式下也放行，都不在冒烟里。

每一轮的结果记一行在这里：

| 日期 | 分支和提交 | 在哪跑 | 结果 |
| --- | --- | --- | --- |
| 2026-12-17 | `t3/upstream-sync-agent-scheduled-send` 022f5c3f | as0，`SLK_SAFE_MODE=1` | `auth test`、`unreads`、`message list` 频道、`message list --thread-ts`（45 条）、`draft list`、`scheduled list`、`later list` 都退出码 0、出 JSON；频道和 thread 的 ts 跟装着的 agent.5 一模一样；`listen` 30 秒收到 6 行 |
| 2026-12-21 | `sync/upstream-2026-12-21` d3629319（上游 v0.64.1） | as0，`scripts/agent-smoke.sh` | 退出码 0：`auth test`、`channel list`（含 `--cursor`）、`message list` 三种、`message get`、`user get`、`unreads`、`draft list`、`scheduled list`、`later list` 两版一样；`listen` 25 秒只字段一样。发了 `v0.64.1-agent.1` |

## 哪些先问

- 推 main、打 tag、发版，每次都先问 Quentin。测试没过、冒烟没跑成（真 Slack 没验）的不问，先弄好。
- 不对真 Slack 做任何别人看得见的写。
- skill 在这个仓库的 `skills/slk/` 里改：每次都要用的放 `SKILL.md`，用到才查的放 `references/`；发完版在 quentin-hq 跑 `bun hq/scripts/skills.mjs update slk` 把它更新过去。

## 发版

照 `scripts/agent-release.sh <tag>` 打包，以前 agent.3 到 .5 就是这么在本机手动打、手动传的（quentin-hq 的 `shared/features/slack.md`「改了 slk、发新版」记着原来的做法）。
不能直接跑 `goreleaser release`：仓库里的 `.goreleaser.yaml` 是上游的，会发到 `gammons/slk` 和 gammons 的 Homebrew tap。

1. 改动推进 main 之后，切到 main 上 `git merge --ff-only origin/main`（工作区要干净，脚本拿 HEAD 的提交打包）。
2. 跑 `scripts/agent-release.sh v<上游版本>-agent.<N>`，比如这一轮合到上游 0.64，第一版是 `v0.64.0-agent.1`。
   脚本照 `.goreleaser.yaml` 的 ldflags、build tags 和 `-trimpath`，给 darwin（cgo 开，要在 Mac 上跑）、linux（cgo 关）的 arm64、x86_64 各 `go build` 一份，
   darwin 的两份用 Developer ID 签名（没有证书的 Mac 上脚本会停下；identifier 不能改，改了新版就读不到旧版存的登录态），
   每份和 `README.md`、`LICENSE` 一起打成 `slk_<版本>_<os>_<arm64|x86_64>.tar.gz`，加 `checksums.txt` 和 Homebrew 用的 `slk.rb`，放在 `dist/<tag>/`。
   `.goreleaser.yaml` 里这些参数要是被上游改了，脚本会停下来，先把脚本对齐再打。
3. 核一下：四个包的名字和上一版一样，本机那个包里的 `slk --version` 打出新版本号和这次的完整 commit。
4. 脚本最后打印 `git tag`、`git push origin <tag>`、`gh release create <tag> --verify-tag …` 三条命令，它自己一条都不跑。
   测试和冒烟都过了、Quentin 点了头再跑（见「哪些先问」）。release 正文照以前，一句话说这一版改了什么。
5. release 发出来之后更新 Homebrew：脚本打印的最后三条命令，把 `dist/<tag>/slk.rb` 拷进 [luoxiu/homebrew-tap](https://github.com/luoxiu/homebrew-tap) 的 `Formula/`，提交、推 main。
   漏了这步，`brew upgrade` 的人就停在旧版。要先有 release 再推，不然这中间 `brew install` 会下载失败。formula 要改就改 `scripts/brew-formula.sh`，别直接改 tap。
6. 两台升级：mise 装的 `github:luoxiu/slk`，从 luoxiu/slk 的 GitHub release 拿包，`GITHUB_TOKEN="$(gh auth token)" mise install github:luoxiu/slk@<版本>`，旧版留着。
   不带 token 时 mise 匿名调 GitHub API，常被限流报 403。升完 Ivy 的 `slk listen` 要换成新版，怎么换、怎么核在 quentin-hq 的 `hq/tasks/ivy-tasks/t3-sync.md`「每周怎么跑」。
