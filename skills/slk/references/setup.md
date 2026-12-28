# 安装、登录、报错

每台电脑做一次。

1. 装程序。**要装这个 fork，brew 要写全名 `luoxiu/tap/slk`**：`gammons/tap/slk` 是原版，没有这里的命令。

   ```bash
   # 有 Homebrew（升级：brew update && brew upgrade luoxiu/tap/slk）
   brew install luoxiu/tap/slk
   # 或者用 mise（升级再跑一次这条）
   mise use -g github:luoxiu/slk@latest
   # 都没有，从 https://github.com/luoxiu/slk/releases 下载对应平台的包，把里面的 slk 放进 PATH
   ```

   用浏览器下载的包，macOS 会给程序打上隔离标记、拒绝运行（程序没有经过 Apple 公证），解开后跑一次 `xattr -d com.apple.quarantine <路径>/slk`。用 brew、mise 装的没有这个问题。

   装完 `slk --version` 应该带 `-agent` 字样，比如 `slk 0.34.0-agent.1`。
   报 `mise ERROR No version is set for shim: slk`，是装了但没设成全局版本（比如之前只用 `mise exec` 跑过），再跑一次上面的 `mise use -g`。

2. 登录。这一步要用户自己在终端里跑，agent 不要替他跑：它是交互式的，macOS 会弹一次钥匙串要他的电脑密码。

   ```bash
   slk --add-workspace            # 从 Slack 桌面版导入（桌面版要先登录着）
   slk --add-workspace --browser  # 没装桌面版时，从浏览器的会话导入
   ```

   导入之后，macOS 上带签名的发布版把 token 和 cookie 存在钥匙串里（服务名 `slk`），只有同一签名的 slk 读得到，之后跑命令、升级都不弹框；
   `~/.local/share/slk/tokens/` 里只剩 workspace 名字这类信息。从旧版升上来，第一条命令会自动把明文搬进钥匙串。
   Linux、自己编的没签名的版本照旧存在那个目录的文件里。两处都不要读、打印或拷贝。
   `slk auth test` 的 `credential_store` 说明现在用的是哪种：`keychain` 或 `file`。

3. 登了不止一个 workspace 时，定一个默认的，否则每条命令都要带 `--workspace`：

   ```bash
   slk --list-workspaces          # 看各 workspace 的 SLUG
   ```

   在 `~/.config/slk/config.toml` 里加（这个文件 slk 自己也会写，只加这两行，别的别动）：

   ```toml
   [general]
   default_workspace = "your-workspace"
   ```

4. 验证：

   ```bash
   slk auth test
   # {"ok":true,"team_id":"T…","team":"example","user_id":"U…","user":"…","url":"https://example.slack.com/","credential_store":"keychain"}
   ```

   退出码 2 就是没登录或登录失效，请用户重跑第 2 步。
   退出码 1、报 `reading credentials … from the macOS keychain`，是登录还在、只是读不到，不要重新登录：
   `keychain is locked` 多半是经 SSH 跑的，到那台电脑的桌面会话里跑；`keychain refused` 是用了没签名的 slk，换成发布版。
