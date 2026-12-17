# 每周同步上游

luoxiu/slk 是 gammons/slk 的 fork，多出来的只有 agent 用的 JSON 命令（`slk message …`、`slk unreads`、`slk listen` 这些）和它们的文档。
上游每周都在动，这一页是每周那一轮照着跑的步骤：怎么合、哪几块常冲突、怎么验、哪些事不做。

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

有冲突就照下一节解。解完、改完编译错，按「怎么验」全跑一遍，过了再提交：

```sh
git commit   # merge 提交，说明里写上游合到哪个版本、解了哪些冲突、改了哪些上游测试
git push -u origin HEAD
```

然后开 PR 到 `luoxiu/slk` 的 main，PR 里写清楚 agent 命令的行为有没有变。
解不动（比如上游把某块整个重写了，不确定 fork 的行为怎么保住）就 `git merge --abort`，在报告里写卡在哪个文件、为什么，不硬合。

最后核一遍 fork 相对上游多出来的东西，应该只有下面这些：

```sh
git diff --stat upstream/main HEAD
```

| 文件 | 是什么 |
| --- | --- |
| `cmd/slk/agentcmd*.go`、`internal/slack/agentcmd*.go` | agent 命令，全是 fork 自己的文件，上游不碰 |
| `cmd/slk/main.go` | 3 处插入，见下面第 1 条 |
| `internal/slack/drafts.go` | `listDrafts` 多一个 `activeOnly` 参数，见第 3 条 |
| `internal/slack/mrkdwn/lexer.go`、`parser.go`、`cjk_url_test.go` | 中文旁边的 URL，见第 4 条 |
| `internal/slack/mrkdwn/convert_test.go`、`internal/ui/messages/blockkit/richtext_mrkdwn_user_test.go` | 改了上游 3 个测试用例的期望，见第 4 条 |
| `skills/slk/SKILL.md`、`docs/agent-cli/`、`docs/superpowers/specs/2026-11-12-agent-cli-design.md` | 文档 |

多出别的文件，就是这一轮合的时候带进了不该有的改动，先查清楚再推。

## 常冲突的几块

1. `cmd/slk/main.go`。fork 在这里只加了 3 处：
   - 子命令 switch 里一行 `case "message", "channel", … "later": os.Exit(runAgentCommand(os.Args[1:]))`；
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
   上游自己的 49c011f7 本来就是这样，后来重写时退回去了，所以 fork 在 `lexer.go` 里把这些字符各自切成一个词（`isSoloRune`），
   `parser.go` 的裸 URL 不吃这种词（`urlWord`、`tokenNoneOfBare`、`bare` 参数），并改了上游 3 个测试用例的期望（用例旁边有 `Fork:` 注释）：
   - `convert_test.go` 里 "followed by CJK text"、"followed by full-width paren"；
   - `richtext_mrkdwn_user_test.go` 里 `ftp://x.example/日本.txt`。

   上游再改这两个文件，先看冲突里它想做什么，再把上面的行为补回去，不要整块挑一边。
   验：`go test ./internal/slack/mrkdwn/ ./internal/ui/messages/... ./internal/ui/compose/`，`TestConvert_URLNextToCJK` 必须过。

5. 带附件发消息。`cmd/slk/agentcmd_files.go` 的 `agentUploadMayHavePosted` 判断「上传失败时消息可能已经发出去」，靠的是上游 `internal/slack/upload.go` 报错里的 `completing upload: ` 前缀。
   上游改了这句报错，`TestAgentSendAttachCompleteFailureMayHavePosted` 会挂，跟着改前缀。

6. 发消息的正文格式。agent 命令的正文、草稿正文、附件说明，都原样当上游 composer 的输入发，现在是 Slack mrkdwn（`*粗*`，`**` 不是粗体）。
   上游要是再换输入格式，`skills/slk/SKILL.md` 的「正文格式」一节和设计文档要一起改，这个改动 agent 看得见，PR 里要写出来。

7. `AGENTS.md`、`README.md`、CI、`.goreleaser.yaml`、`Makefile`：fork 不改，冲突一律取上游的。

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

对真 Slack 只跑只读命令，开安全模式，用这一轮刚编出来的二进制，不用机器上装的那个：

```sh
go build -o /tmp/slk-sync ./cmd/slk
export SLK_SAFE_MODE=1           # 写命令一律拒绝
S=/tmp/slk-sync
$S auth test
$S unreads --max-messages 3
$S message list '#<一个频道>' --limit 5
$S message list '<一条有回复的消息的 permalink>'      # 读整个 thread
$S message draft list
$S message scheduled list
$S later list --limit 5
$S listen > /tmp/slk-listen.jsonl & P=$!; sleep 30; kill $P; wc -l /tmp/slk-listen.jsonl
```

每条都要输出 JSON、退出码 0；`listen` 30 秒里有人说话就该收到几行。
`channel mark` 会改已读状态，不放进冒烟。
机器上没登录 Slack（`auth test` 报 `no Slack workspace is signed in`）就跳过这一段，报告里写明「真 Slack 没验」，不要自己去 `--add-workspace`。

## 不做的事

- 不推 main，不打 tag，不发 release，不升级机器上用 mise 装的 slk。这几件都要等 Quentin 点头。
- 不对真 Slack 做任何别人看得见的写。
- 不改 quentin-hq 仓库；`skills/slk/SKILL.md` 在这个仓库里改，HQ 那份由 Quentin 自己更新。

## 发版

仓库里没有写下来的发版流程，下面是现在查到的情况。真要发，先跟 Quentin 对一下步骤。

- fork 发过的版本是 `v0.34.0-agent.2` 到 `.5`，都是 luoxiu 在 GitHub 上手动发的，release 挂在 main 上，正文一句话说这一版改了什么。
- 资产是 `slk_<版本>_darwin_arm64.tar.gz`、`darwin_x86_64`、`linux_arm64`、`linux_x86_64` 四个包加 `checksums.txt`，是 goreleaser 的打包命名。
- 仓库里的 `.goreleaser.yaml` 是上游的：release 发到 `gammons/slk`，Homebrew cask 推到 `gammons/homebrew-tap`。
  `.github/workflows/release.yml` 在推 `v*` tag 时跑，luoxiu/slk 上从来没跑过 Actions。所以在 fork 上不能直接 `goreleaser release`，会往上游的仓库发。
- 版本号的样子是 `v<上游版本>-agent.<N>`，这一轮合到上游 0.64，下一个版本照这个规则会是 `v0.64.0-agent.1`。
- 两台机器用 mise 装 slk，从 luoxiu/slk 的 GitHub release 拿包。发版之后升级也要等 Quentin 点头。
