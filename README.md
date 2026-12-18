# dot

**English** · [简体中文](README.zh-CN.md)

`dot` keeps application settings, AI agent instructions, skills, apps and workspace repositories in sync across Windows, macOS and Linux. The CLI is called **`dots`** to avoid a name collision with Graphviz's `dot`.

## Set up a machine

Run one command on a fresh Windows, macOS, or Linux machine. The bootstrap script automatically:

1. Auto-detects a local, phone-hotspot gateway, or LAN HTTP proxy if GitHub is not directly reachable, and installs `git` if missing.
2. Prompts for your standalone `dots.rules` (default `git@github.com:Zhaoyikaiii/dots.rules.git`) and private `dots.values` (default `git@github.com:Zhaoyikaiii/dots.values.git`) Git URLs — press Enter to accept defaults, or type `skip`. Set `DOT_RULES_REPO` / `DOT_VALUES_REPO` to override non-interactively.
3. Verifies GitHub SSH authentication (`ssh -T git@github.com`). On a new machine without a key, it generates `~/.ssh/id_ed25519`, copies the public key to your clipboard, and waits while you paste it at `https://github.com/settings/ssh/new`.
4. Clones `dot`, downloads the SHA256-verified prebuilt `dots` binary from GitHub Releases (no Go toolchain needed to start; falls back to source build if `DOT_BUILD_FROM_SOURCE=1`), and runs `dots bootstrap` in two phases:
   - **Phase 1 (Proxy Handover)**: When Clash Verge Rev is not installed yet, installs `clash-verge-rev` first, provisions Clash subscriptions from `dots.values`, and pauses so you can disconnect from your phone hotspot, switch to normal PC Wi-Fi, and turn on Clash Verge Rev (use `--no-proxy-pause` for unattended runs).
   - **Phase 2 (Full Setup)**: Clears any temporary phone proxy, switches to local Clash proxy / TUN, and installs all remaining apps (including `go` and `just`), workspace repos, dotfiles, and rules.

**Windows · PowerShell**

```powershell
Invoke-RestMethod https://raw.githubusercontent.com/Zhaoyikaiii/dot/main/scripts/bootstrap.ps1 | Invoke-Expression
```

**macOS and Linux · POSIX shell**

```sh
curl -fsSL https://raw.githubusercontent.com/Zhaoyikaiii/dot/main/scripts/bootstrap.sh | sh
```

These commands run the [PowerShell](scripts/bootstrap.ps1) or [shell](scripts/bootstrap.sh) installer from `main`. Each clones or fast-forwards the checkout, builds with CGO disabled, then runs `dots bootstrap`. This clones missing repos, installs missing apps, applies dotfiles and syncs global rules and skills, in that order.

**To preview first**, set `$env:DOT_SKIP_BOOTSTRAP = '1'` in PowerShell or `export DOT_SKIP_BOOTSTRAP=1` in a POSIX shell before running the installer. Then run `dots bootstrap --dry-run`. Run `dots bootstrap --skip-apps` to set up the rest without installing software.

| Installer setting | Windows | macOS and Linux |
| --- | --- | --- |
| `DOT_REPO` | `Zhaoyikaiii/dot` | `Zhaoyikaiii/dot` |
| `DOT_DIR` | `D:\workspace\dot` if D exists, otherwise `$HOME\workspace\dot` | `$HOME/workspace/dot` |
| Binary directory | `%LOCALAPPDATA%\Programs\dots` | `DOT_BIN_DIR`, default `$HOME/.local/bin` |

Windows adds the binary directory to the user and current process PATH. On Unix, add it to your shell profile if prompted. For a custom checkout, use `dots --repo <path> status` or run inside the checkout. The installer reads `DOT_REPO` as a GitHub owner/repo. The CLI reads it as a local directory, so clear any slug override before using the CLI directly. Set `DOT_WORKSPACE` to change the workspace root separately.

### App groups and prerequisites

[apps.yaml](manifests/apps.yaml) organizes workstation software into dependency-ordered groups:

- `core`: `git`, `gh`, `just`, `ripgrep`, `fd`, `fzf`, `starship`, `jq`, `pwsh` (Windows), `git-cliff`, `prek`
- `toolchains`: `go`, `node`, `pnpm`, `python`, `uv`, `rustup`, `docker`
- `lsp`: `gopls`, `rust-analyzer`, `basedpyright`, `typescript-language-server`
- `linters`: `golangci-lint`, `ruff`, `clippy`, `rustfmt`, `biome`, `eslint`
- `fonts`: `jetbrains-mono-nerd-font` (per-user install on Windows without UAC, Homebrew cask on macOS, `~/.local/share/fonts` + `fc-cache` on Linux)
- `network`: `clash-verge-rev` (subscriptions automatically provisioned from `dots.values`), `tailscale`
- `security`: `1password`, `1password-cli` (`op`)
- `editors`: `zed`, `obsidian`, `sublime`, `alacritty`
- `browsers`: `chrome`, `1password-chrome-ext` (auto-registers the 1Password Chrome extension without admin privileges)
- `daily`: `wetype` (WeType / 微信输入法), `wechat` (WeChat 4.x), `spotify`
- `agents`: `codex`, `agy`, `magpie`, `herdr`, `hc-zed`

Review [apps.yaml](manifests/apps.yaml) before installing; some entries run vendor scripts (`uv`, `rustup`, `just`, `zed`, `agy`, `herdr`). Windows uses WinGet and macOS uses Homebrew. Linux targets Debian/Ubuntu with `sudo`, APT, Bash, and curl (configure Sublime Text APT repo and Flathub for GUI apps). For headless servers or CLI-only setups, run `dots bootstrap --group core,toolchains,lsp,linters`. If a toolchain updates `PATH`, open a new terminal and rerun `dots apps install`.

## Daily use

Run `dots status` and `dots diff` before choosing a direction. The diff shows local lines with `-` and the rendered repository version with `+`.

| Command | What it does |
| --- | --- |
| `dots status` | Show Git state, managed files, pending rule changes and workspace repos. |
| `dots diff --module zed` | Preview Zed changes. Omit `--module` for all modules. |
| `dots pull` | Rebase from the remote, then apply configs, rules and skills. Use `--no-git` to apply the current checkout. |
| `dots save` | Capture local settings, scan changed content for secrets, commit changes and push to origin when available. |
| `dots sync` | Capture and commit local changes, rebase, apply the result and push. Use `--no-push` to keep commits local. |
| `dots rules init` / `list` / `status` | Scaffold a standalone `dots.rules` repo or inspect profiles, Git state, and global AI targets. |
| `dots rules pull` / `sync` / `save` | Pull `dots.rules` and sync global instructions & skills, sync local edits, or secret-scan, commit & push `dots.rules`. |
| `dots rules apply --profile go --dir ../seed` | Copy project rules from `dots.rules` and update the managed block in the project's `AGENTS.md`. |
| `dots values init` / `dots values status` | Scaffold a private `dots.values` repo or inspect configured Clash subscriptions (URLs masked) and private overlays. |
| `dots values pull` / `dots values apply` / `dots values save` | Sync private `dots.values` over Git, provision Clash Verge Rev `profiles.yaml` + subscriptions & `zed_local`, or commit & push private edits. |
| `dots apps list` / `dots apps install --group toolchains,lsp,linters` | Check installed apps or install selected groups (`core`, `toolchains`, `lsp`, `linters`, `fonts`, `network`, `editors`, `browsers`, `daily`, `agents`). Use `--only` for specific apps. |
| `dots workspace status` / `dots workspace init` | Check or clone missing repositories. Existing clones stay in place. |
| `dots bootstrap` | Run setup. Pass `--rules-repo` / `--values-repo` to bind standalone repos, `--group` to filter apps, or `--skip-*` to skip steps. |
| `dots doctor` | Check tools, validate manifests and scan tracked files in `configs/` and `rules/` for secrets. |

**Review before publishing.** Both `save` and `sync` can stage the entire checkout, including unrelated files. For a local review, run `dots save --no-commit`, then `git status --short` and `git diff`. To preview writes without contacting the remote, use `--dry-run`. For example, `dots pull --dry-run --os darwin` previews macOS targets against the current checkout.

## What gets synced

- [dotfiles.yaml](manifests/dotfiles.yaml) maps Zed, Sublime Text, Alacritty, PowerShell and Windows Terminal. Missing optional files are skipped. A pull backs up replaced files in a sibling `.dot-backups/` directory and keeps five snapshots by default.
- Zed settings merge the shared JSON, platform overlay and preserved local values, in that order. SSH connections, proxy, model and agent servers, prediction API, terminal shell and environment stay local. Keep credentials out of the checkout.
- **Standalone `dots.rules` separation**: AI agent instructions (`AGENTS.base.md`), reusable `rules/*.md`, `skills/`, and `rules.yaml` live in their own repository (default `<workspace>/dots.rules`, see [examples/dots.rules/rules.example.yaml](examples/dots.rules/rules.example.yaml) or run `dots rules init`). The shared target writes to `~/.agents/`, and Codex, Claude, agy, and Zed are updated when their config directories exist. A replaced global instruction file gets a one-time `.dot-bak` backup.
- [workspace.yaml](manifests/workspace.yaml) lists TheForest, seed and the optional dot checkout. By default the workspace is `D:\workspace` when available on Windows and `~/workspace` elsewhere.
- **Private `dots.values` separation**: Keep sensitive data (Clash Verge Rev subscription URLs, private Zed `proxy`/`ssh_connections`, private files) in a separate private Git repository instead of `dot`. See [examples/dots.values/values.example.yaml](examples/dots.values/values.example.yaml) or run `dots values init` to create one. The bound repo URL is stored locally in `~/.config/dots/dot.yaml` and never committed to `dot`.

## Development

Run `just --list` for recipes. `just build` writes `build/dots.exe` or `build/dots`. `just install` builds directly to the default binary directory. `just fmt` and `just lint` use golangci-lint v2. `just check` runs lint, tests and vet. `just doctor` runs the CLI checks from source.

CI tests, vets and builds on all three operating systems. Tags matching `v*.*.*` publish amd64 and arm64 archives with SHA-256 checksums. A release binary still needs a checkout for its manifests and source files.
