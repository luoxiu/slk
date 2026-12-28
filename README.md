<div align="center">

# slk

**给 agent 用的 Slack 命令行**

让 Claude Code 这类 agent 读、搜、起草、发 Slack 消息，实时收新消息。

[![release](https://img.shields.io/github/v/release/luoxiu/slk?label=release&color=5b3a8c)](https://github.com/luoxiu/slk/releases/latest) ![macOS 和 Linux](https://img.shields.io/badge/macOS%20%C2%B7%20Linux-444) [![MIT](https://img.shields.io/badge/license-MIT-444)](LICENSE)

[安装](#安装) · [能做什么](#能做什么) · [安全](#安全) · [升级](#升级) · [常见问题](#常见问题)

<img src="docs/assets/agent-cli/hero.gif" width="840" alt="跟 agent 说一句「看下 Elena 在问什么，起草个回复」，它用 slk 读完消息，把回复放进 Slack 草稿，人看一眼再点发送">

</div>

- **不用建 Slack app。** 用你自己的登录态，你能看到的频道和私信，agent 都能读。
- **先起草，你来发。** 回复放进 Slack 草稿，你看一眼再点发送。
- **快。** 搜索一般 1 秒以内，新消息 0.3 秒左右就到（[怎么测的](docs/agent-cli/benchmark.md)）。
- **每条命令都输出 JSON**，agent 直接用。

> [!WARNING]
> slk 走的是 Slack 网页版的内部接口，不是官方 API，可能违反 Slack 的服务条款，要不要用自己判断。
> 发出去的消息、加的 reaction 都是以你本人的身份。

## 安装

**让 agent 装**，把这句发给它：

```text
读 https://raw.githubusercontent.com/luoxiu/slk/main/skills/slk/SKILL.md
照它帮我装好 slk，再把仓库里的 skills/slk 文件夹装成你的 skill
```

**自己装**，用 Homebrew：

```bash
brew install luoxiu/tap/slk
```

用 [mise](https://mise.jdx.dev) 的跑 `mise use -g github:luoxiu/slk@latest`。两样都没有，从 [Releases](https://github.com/luoxiu/slk/releases/latest) 下载对应平台的包，把里面的 `slk` 放进 PATH。

**登录一次**，这步要在你自己的终端里跑，macOS 会弹窗要电脑密码：

```bash
slk --add-workspace            # 从 Slack 桌面版导入，桌面版要登录着
slk --add-workspace --browser  # 没装桌面版，从浏览器导入
slk auth test                  # 看到 "ok":true 就好了
```

## 能做什么

| 想做的事 | 命令 |
| --- | --- |
| 读一整个 thread | `slk message list "<消息链接>"` |
| 搜消息 | `slk search messages "release" --limit 10` |
| 看未读 | `slk unreads` |
| 列自己订阅的 thread | `slk thread list` |
| 连附件一起读 | `slk message get "<消息链接>" --download-files` |
| 起草回复，自己点发送 | `slk message draft create "<消息链接>" "正文"` |
| 直接发 | `slk message send C123 "正文"` |
| 定时发 | `slk message send C123 "正文" --in 2h` |
| 看 Later 里存的消息 | `slk later list` |
| 实时收消息，一行一个 JSON | `slk listen` |

全部命令看 `slk --help`，参数和输出看 [skills/slk](skills/slk/SKILL.md)。

## 安全

**登录态存在哪**

| 怎么装的 | 存在哪 | 谁能直接读到 |
| --- | --- | --- |
| macOS，brew、mise 或 Releases 的包 | 钥匙串 | 只有 slk |
| Linux，或自己编译的 | `~/.local/share/slk/tokens/` 里的文件 | 以你的身份运行的程序 |

想知道现在是哪种，看 `slk auth test` 里的 `credential_store`。

**不想让 agent 直接发消息**，给它的环境设上：

```bash
export SLK_SAFE_MODE=1
```

读消息、建草稿照常，发、改、删、加 reaction 都会被拒绝。

**挡不住的**

- 钥匙串只防登录态被拷走。以你的身份运行的程序，还是可以直接调 slk 读写你的 Slack。
- 安全模式是个环境变量，防的是 agent 手滑。它要是存心去掉，拦不住。

## 升级

```bash
brew update && brew upgrade luoxiu/tap/slk   # 用 brew 装的
mise use -g github:luoxiu/slk@latest         # 用 mise 装的
slk --version
```

手动下载的，去 [Releases](https://github.com/luoxiu/slk/releases/latest) 下新版，换掉旧的 `slk`。每版改了什么也写在那里。

- `slk listen` 要是一直开着，升级后重启它，不然跑的还是旧版。
- 从 0.64.1-agent.6 或更早的版本升上来，macOS 上第一条命令会把登录态搬进钥匙串，不用重新登录。搬完就不能退回旧版了，旧版读不到。

## 常见问题

<details>
<summary>macOS 说程序打不开</summary>

用浏览器下载的包会这样，跑一次 `xattr -d com.apple.quarantine <路径>/slk`。用 brew、mise 装的没有这个问题。

</details>

<details>
<summary>能用 <code>brew install slk</code> 吗</summary>

要写全名：`brew install luoxiu/tap/slk`。官方 Homebrew 里没有 slk，`gammons/tap/slk` 是[原版](https://github.com/gammons/slk)，没有这里的命令。装对了，`slk --version` 里带 `-agent`。

</details>

<details>
<summary>报 <code>keychain is locked</code></summary>

多半是通过 SSH 跑的。到那台电脑的桌面上打开终端再跑，不用重新登录。

</details>

<details>
<summary>登录失效了</summary>

命令退出码是 2，就是没登录或者登录失效，重跑一次 `slk --add-workspace`。

</details>

<details>
<summary>登了好几个 workspace</summary>

每条命令加 `--workspace <名字>`，或者在 `~/.config/slk/config.toml` 里写一个默认的：

```toml
[general]
default_workspace = "your-workspace"
```

名字用 `slk --list-workspaces` 看，取 SLUG 那一列。

</details>

## 和原版的关系

fork 自 [gammons/slk](https://github.com/gammons/slk)，一个 Slack 终端客户端。这里加了给 agent 用的命令，终端界面怎么用看原仓库。

非官方项目，跟 Slack Technologies, LLC 和 Salesforce, Inc. 没有关系。Slack 是 Slack Technologies, LLC 的商标。

[MIT](LICENSE) © Grant Ammons
