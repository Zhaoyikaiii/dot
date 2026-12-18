# Working on dot

`dot` is the public repository for the `dots` CLI, shared non-sensitive dotfiles,
application manifests, and cross-platform bootstrap installers. The executable is
named `dots` so Graphviz can keep the command `dot`.

## Three-repository boundary

Keep concerns strictly separated across three repositories:

- **`dot` (PUBLIC — this repo)**: `dots` Go CLI (`cmd/dots`, `internal/`), non-sensitive
  `configs/`, `manifests/{apps,dotfiles,workspace}.yaml`, `scripts/bootstrap.{ps1,sh}`,
  and `examples/`. Never commit secrets, subscription URLs, private SSH hosts, or
  personal agent rules/skills here.
- **`dots.rules` (PRIVATE)**: Standalone repository for `rules.yaml`, `AGENTS.base.md`,
  `rules/*.md`, and `skills/`. Manage via `dots rules status|pull|sync|save|apply`.
- **`dots.values` (PRIVATE)**: Standalone repository for `values.yaml` (Clash Verge Rev
  subscriptions, optional `zed_local`, private `files/`). Manage via
  `dots values status|pull|apply|save`.

## Maintenance vs. release rules

`dots` reads manifests and configs from disk at runtime:

- **Config / manifest-only edits DO NOT require a release or rebuild**:
  - Adding, removing, or updating apps in `manifests/apps.yaml`
  - Updating `configs/`, `manifests/dotfiles.yaml`, `manifests/workspace.yaml`,
    `scripts/bootstrap.{ps1,sh}`, or docs
  - Push directly to `main`; other machines pick changes up via `dots pull` /
    `dots apps install` immediately.
- **Cut a new `v*.*.*` release tag ONLY when Go CLI code changes** (`cmd/dots` or
  `internal/**`) and users need updated prebuilt binaries on GitHub Releases
  (`git tag vX.Y.Z && git push origin vX.Y.Z`).
- **Keep installers release-first**: `scripts/bootstrap.ps1` and `scripts/bootstrap.sh`
  must download and SHA-256 verify the prebuilt release binary first (requiring only
  `git` upfront) and fall back to installing `go` and compiling only when no release
  binary is available or `DOT_BUILD_FROM_SOURCE=1`.
- **Preserve the two-step proxy handover**: Do not break LAN/hotspot proxy discovery
  or the Phase 1 (`clash-verge-rev` + `dots.values` subscription + Wi-Fi switch pause)
  to Phase 2 (`local Clash / TUN` full setup) flow in `internal/cli/bootstrap.go`.

## Change checklist

- Read [internal/config/types.go](internal/config/types.go) before editing
  [manifests/](manifests/). Match YAML tags and verify every file path and filename
  case on disk.
- Check package managers against `internal/apps/installer.go` (`winget`, `scoop`,
  `brew`, `brew-cask`, `apt`, `pacman`, `npm`, `pnpm`, `go`, `uv`, `rustup`, `cargo`,
  `cmd`). Verify exact WinGet IDs / Homebrew casks before committing.
- Test Windows, Darwin, and Linux mappings with `dots bootstrap --dry-run --os <os>`
  or `dots apps install --dry-run --os <os>`.
- Keep [English](README.md) and [Chinese](README.zh-CN.md) docs in sync.

## Verify changes

- Run `just fmt` and `just check` (enforces `golangci-lint fmt --diff`,
  `golangci-lint run`, `go test ./...`, and `go vet ./...`) for Go edits.
- Run `just doctor` (or `dots doctor`) to validate manifests and secret-scan tracked
  configs.
- Validate installers with PowerShell's `Parser.ParseFile` (`scripts/bootstrap.ps1`)
  and `sh -n scripts/bootstrap.sh`.
- Use `--dry-run` before running mutating commands (`pull`, `bootstrap`, `apps install`).
  Review `git status` and use `dots save --no-commit` before publishing.
