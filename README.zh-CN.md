# dot

[English](README.md) · **简体中文**

`dot` 用于在 Windows、macOS 和 Linux 之间同步应用配置、AI 助手规则、技能、常用软件和工作区仓库。命令行工具取名为 **`dots`**，避免与 Graphviz 的 `dot` 命令冲突。

## 初始化新机器

在全新的 Windows / macOS / Linux 机器上只需执行一条命令，引导脚本会自动完成：

1. 自动探测本机、手机热点网关或局域网代理（若无法直连 GitHub），仅在缺少 `git` 时自动补装 `git`。
2. 提示确认独立的 `dots.rules`（默认 `git@github.com:Zhaoyikaiii/dots.rules.git`）与私有 `dots.values`（默认 `git@github.com:Zhaoyikaiii/dots.values.git`）仓库地址——直接按回车采用默认值，输入 `skip` 可跳过（非交互环境可设 `DOT_RULES_REPO` / `DOT_VALUES_REPO`）。
3. 自动检测 GitHub SSH 认证（`ssh -T git@github.com`）；如果新机器还没有密钥，会自动生成 `~/.ssh/id_ed25519`、复制公钥到剪贴板，并在终端等你粘到 `https://github.com/settings/ssh/new` 后按回车继续。
4. 克隆 `dot`，直接从 GitHub Releases 下载并校验 SHA256 预编译好的 `dots` 可执行文件（无需提前装 Go/Just，下载失败或设置 `DOT_BUILD_FROM_SOURCE=1` 时自动回退源码编译），然后分两步执行 `dots bootstrap`：
   - **第一步（代理交接）**：若尚未安装 Clash Verge Rev，会最先安装 `clash-verge-rev` 并从 `dots.values` 写入订阅，然后暂停提示你**断开手机热点、切回电脑正常 Wi-Fi 并开启 Clash Verge Rev**（无人值守可加 `--no-proxy-pause`）。
   - **第二步（全速安装）**：按回车后自动清理临时手机代理、切换到本机 Clash 代理 / TUN，全速完成剩余全部软件（含 `go` 与 `just`）、工作区、dotfiles 与规则同步。

**Windows · PowerShell**

```powershell
Invoke-RestMethod https://raw.githubusercontent.com/Zhaoyikaiii/dot/main/scripts/bootstrap.ps1 | Invoke-Expression
```

**macOS 和 Linux · POSIX shell**

```sh
curl -fsSL https://raw.githubusercontent.com/Zhaoyikaiii/dot/main/scripts/bootstrap.sh | sh
```

上述命令会执行 `main` 分支上的 [PowerShell 脚本](scripts/bootstrap.ps1)或 [shell 脚本](scripts/bootstrap.sh)。脚本先克隆仓库，已有仓库则仅做快进更新，然后禁用 CGO 编译程序，最后运行 `dots bootstrap`。初始化依次克隆缺失的仓库、安装缺少的应用、应用本地配置、同步全局规则和技能。

**想先预览改动时**，请在运行安装脚本前，在 PowerShell 中设置 `$env:DOT_SKIP_BOOTSTRAP = '1'`，或在 POSIX shell 中执行 `export DOT_SKIP_BOOTSTRAP=1`。装好命令行工具后，运行 `dots bootstrap --dry-run` 查看计划。如需跳过软件安装、执行其他步骤，运行 `dots bootstrap --skip-apps`。

| 安装选项 | Windows | macOS 和 Linux |
| --- | --- | --- |
| `DOT_REPO` | `Zhaoyikaiii/dot` | `Zhaoyikaiii/dot` |
| `DOT_DIR` | 有 D 盘时为 `D:\workspace\dot`，否则为 `$HOME\workspace\dot` | `$HOME/workspace/dot` |
| 可执行文件目录 | `%LOCALAPPDATA%\Programs\dots` | 由 `DOT_BIN_DIR` 指定，默认为 `$HOME/.local/bin` |

Windows 脚本会将安装目录加入用户和当前进程的 PATH。Unix 脚本会在需要时提示你把目录加入 shell 配置文件。自定义仓库目录后，可在该目录内执行命令，或用 `dots --repo <路径> status` 指定位置。安装脚本将 `DOT_REPO` 视为 GitHub 的「所有者/仓库名」，而 CLI 将其视为本地路径。直接使用 CLI 前，请清除为安装脚本设置的仓库名。工作区根目录可通过 `DOT_WORKSPACE` 单独指定。

### 软件分组与开发工具链

[apps.yaml](manifests/apps.yaml) 按依赖顺序划分了 7 个软件组，覆盖开箱即用的多语言开发环境：

- `core`：`git`、`gh`、`just`、`ripgrep`、`fd`、`fzf`、`starship`、`jq`、`pwsh`（Windows）、`git-cliff`、`prek`
- `toolchains`：`go`、`node`、`pnpm`、`python`、`uv`、`rustup`、`docker`
- `lsp`：`gopls`、`rust-analyzer`、`basedpyright`、`typescript-language-server`
- `linters`：`golangci-lint`、`ruff`、`clippy`、`rustfmt`、`biome`、`eslint`
- `fonts`：`jetbrains-mono-nerd-font`（Windows 走用户级字体目录与注册表免管理员权限，macOS 走 Homebrew Cask，Linux 写入 `~/.local/share/fonts` 并刷新 `fc-cache`）
- `network`：`clash-verge-rev`（订阅自动由 `dots.values` 注入）、`tailscale`
- `security`：`1password`、`1password-cli`（`op`）
- `editors`：`zed`、`obsidian`、`sublime`、`alacritty`
- `browsers`：`chrome`、`1password-chrome-ext`（免管理员自动预注册 1Password Chrome 插件）
- `daily`：`wetype`（微信输入法）、`wechat`（微信 4.x）、`spotify`
- `agents`：`codex`、`agy`、`magpie`、`herdr`、`hc-zed`

安装前建议先查看 [apps.yaml](manifests/apps.yaml)，其中部分工具会调用官方安装脚本（`uv`、`rustup`、`just`、`zed`、`agy`、`herdr`）。Windows 使用 WinGet，macOS 使用 Homebrew，Linux 默认面向 Debian/Ubuntu（GUI 应用需启用 Sublime Text APT 源和 Flathub）。无桌面环境（如 Linux 开发机）可直接执行 `dots bootstrap --group core,toolchains,lsp,linters`。如新装工具链更新了 PATH，重新打开终端后再次执行 `dots apps install` 即可。

## 日常使用

先用 `dots status` 和 `dots diff` 确认差异，再决定同步方向。差异中的 `-` 表示本地内容，`+` 表示按当前平台生成的仓库版本。

| 命令 | 用途 |
| --- | --- |
| `dots status` | 查看 Git 状态、受管配置、待同步的规则和工作区仓库。 |
| `dots diff --module zed` | 预览 Zed 配置差异。省略 `--module` 可查看全部模块。 |
| `dots pull` | 以 rebase 方式拉取远端更新，再应用配置、规则和技能。加 `--no-git` 可直接应用当前仓库内容。 |
| `dots save` | 将本地配置写回仓库，扫描变更内容中的敏感信息，提交更改，并在有 origin 时推送。 |
| `dots sync` | 保存并提交本地更改，拉取并变基，应用合并后的配置，最后推送。加 `--no-push` 可将提交留在本地。 |
| `dots rules init` / `list` / `status` | 初始化独立 `dots.rules` 仓库模板，或查看规则组合、Git 状态与全局同步目标。 |
| `dots rules pull` / `sync` / `save` | 拉取 `dots.rules` 并同步全局指令与技能，仅同步本地改动，或敏感扫描后提交推送 `dots.rules`。 |
| `dots rules apply --profile go --dir ../seed` | 从 `dots.rules` 复制项目规则，并更新该项目 `AGENTS.md` 中由工具维护的区块。 |
| `dots values init` / `dots values status` | 初始化私有 `dots.values` 仓库模板，或查看已配置的 Clash 订阅（URL 自动脱敏）与私有覆盖项。 |
| `dots values pull` / `dots values apply` / `dots values save` | 拉取私有 `dots.values` 并写入 Clash Verge Rev 订阅（`profiles.yaml`）与 `zed_local`，或提交推送私有配置变更。 |
| `dots apps list` / `dots apps install --group toolchains,lsp,linters` | 查看安装状态或按组安装（`core`、`toolchains`、`lsp`、`linters`、`fonts`、`network`、`editors`、`browsers`、`daily`、`agents`）。用 `--only` 指定单个软件。 |
| `dots workspace status` / `dots workspace init` | 查看或克隆缺失的仓库。已克隆的仓库保持原样。 |
| `dots bootstrap` | 执行初始化。可用 `--rules-repo` / `--values-repo` 绑定独立仓库，`--group` 筛选安装组，或 `--skip-*` 跳过步骤。 |
| `dots doctor` | 检查工具和清单，并扫描 `configs/` 和 `rules/` 中由 Git 跟踪的文件是否包含敏感信息。 |

**推送前请检查整个工作区。** `save` 和 `sync` 都可能暂存仓库中的全部改动，包括无关文件。建议先用 `dots save --no-commit` 保存到本地，再用 `git status --short` 和 `git diff` 检查。加上 `--dry-run` 可以在不访问远端的情况下预览写入操作。例如，`dots pull --dry-run --os darwin` 会根据当前仓库预览 macOS 的目标路径和改动。

## 同步范围

- [dotfiles.yaml](manifests/dotfiles.yaml) 管理 Zed、Sublime Text、Alacritty、PowerShell 和 Windows Terminal。缺失的可选文件会被跳过。覆盖已有文件前，工具会在同级 `.dot-backups/` 目录中保存备份，默认保留五次快照。
- Zed 设置按共享 JSON、平台专用配置、本地保留值的顺序合并。SSH 连接、代理、模型与助手服务、补全接口、终端 shell 和环境变量等信息留在本机。请勿将凭据写入仓库。
- **独立规则与技能仓库（`dots.rules`）**：全局 AI 指令模板（`AGENTS.base.md`）、通用 `rules/*.md`、`skills/` 和 `rules.yaml` 全部独立存放在 `dots.rules` 仓库（默认 `<workspace>/dots.rules`，参考模板见 [examples/dots.rules/rules.example.yaml](examples/dots.rules/rules.example.yaml)，也可用 `dots rules init` 生成）。共享内容写入 `~/.agents/`，Codex、Claude、agy、Zed 仅在对应配置目录存在时更新，首次替换会留 `.dot-bak` 备份。
- [workspace.yaml](manifests/workspace.yaml) 包含 TheForest、seed 和可选的 dot。Windows 有 D 盘时使用 `D:\workspace`，其他情况默认使用 `~/workspace`。
- **敏感配置分离（`dots.values`）**：Clash Verge Rev 订阅地址、Zed 私有 `proxy` / `ssh_connections` 及其他敏感文件统一存放在独立的私有 Git 仓库（`dots.values`），绝不进入 `dot`。参考模板见 [examples/dots.values/values.example.yaml](examples/dots.values/values.example.yaml)，也可用 `dots values init` 一键生成。绑定的仓库地址保存在本机 `~/.config/dots/dot.yaml`，不会提交到 `dot`。

## 开发

用 `just --list` 查看任务。`just build` 生成 `build/dots.exe` 或 `build/dots`。`just install` 直接编译到默认安装目录。`just fmt` 和 `just lint` 使用 golangci-lint v2。`just check` 依次运行静态检查、测试和 vet。`just doctor` 从源码运行诊断。

CI 会在三个操作系统上执行测试、vet 和构建。推送匹配 `v*.*.*` 的标签后，会发布 amd64 和 arm64 压缩包及 SHA-256 校验和。使用已发布的二进制文件时，仍需本地仓库提供清单和源文件。
