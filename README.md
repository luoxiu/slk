# slk：给 agent 用的 Slack 命令行

读、搜、起草、发 Slack 消息，实时收新消息。每条命令都输出 JSON，给 Claude Code 这类 agent 调用。

- 用你自己的 Slack 登录态，不用建 Slack app，也不用 bot token
- `slk listen` 实时推新消息，不用轮询
- 比 agent-slack 快：搜索 1 秒以内，对方要 5 到 16 秒（[速度对比](docs/agent-cli/benchmark.md)）

> [!WARNING]
> slk 走的是 Slack 网页版的内部接口，不是官方 API，可能违反 Slack 的服务条款，要不要用自己判断。
> 发出去的消息、加的 reaction 都是以你本人的身份。

这个仓库 fork 自 [gammons/slk](https://github.com/gammons/slk)，一个 Slack 终端客户端。这里只讲 fork 加的命令行，终端界面怎么用看原仓库。

## 安装

支持 macOS 和 Linux。最省事的是让 agent 读 [skills/slk/SKILL.md](skills/slk/SKILL.md)，它会照着装。自己装：

```bash
mise use -g github:luoxiu/slk@latest
```

没有 [mise](https://mise.jdx.dev) 的，从 [Releases](https://github.com/luoxiu/slk/releases) 下载对应平台的包，把里面的 `slk` 放进 PATH。
macOS 上用浏览器下载的，要先跑一次 `xattr -d com.apple.quarantine <路径>/slk`，不然系统不让运行。

不要用 `brew install` 装：Homebrew 上的是原版，没有这些命令。

然后在自己的终端里登录一次，macOS 会弹窗要电脑密码：

```bash
slk --add-workspace            # 从 Slack 桌面版导入，桌面版要登录着
slk --add-workspace --browser  # 没装桌面版，从浏览器导入
slk auth test                  # 看到 "ok":true 就好了
```

## 升级

```bash
mise use -g github:luoxiu/slk@latest
slk --version
```

手动下载的，去 [Releases](https://github.com/luoxiu/slk/releases) 下新版，换掉旧的 `slk`。每版改了什么也写在那里。

- `slk listen` 要是一直开着，升级后重启它，不然跑的还是旧版。
- 从 0.64.1-agent.6 或更早的版本升上来，macOS 上第一条命令会把登录态搬进钥匙串，不用重新登录。搬完就不能退回旧版了，旧版读不到。

## 用法

```bash
slk message list "<消息链接>"               # 读整个 thread
slk search messages "release" --limit 10    # 搜索
slk unreads                                 # 未读
slk message draft create C123 "正文"        # 建草稿，自己去 Slack 里点发送
slk message send C123 "正文"                # 直接发
slk message send C123 "正文" --in 2h        # 定时发
slk listen                                  # 实时收消息，一行一个 JSON
```

全部命令看 `slk --help`，每条的参数和输出看 [SKILL.md](skills/slk/SKILL.md)。

给 agent 用，建议设 `SLK_SAFE_MODE=1`：能读、能建草稿，发、改、删都会被拒绝。

## 登录态存在哪

- macOS，用 Releases 里的包（mise 装的也是）：存在钥匙串里，只有 slk 自己能读。
- Linux 和自己编译的：存在 `~/.local/share/slk/tokens/` 的文件里，以你的身份运行的程序都能读到。

`slk auth test` 里的 `credential_store` 写着现在用的是哪种，`keychain` 或 `file`。

钥匙串只防登录态被拷走。以你的身份运行的程序，还是可以直接调 slk 读写你的 Slack。

## 声明

非官方项目，跟 Slack Technologies, LLC 和 Salesforce, Inc. 没有关系。Slack 是 Slack Technologies, LLC 的商标。

[MIT](LICENSE) © Grant Ammons
