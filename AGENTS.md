# Working on dot

`dot` is the source of truth for shared workstation settings. The executable
is `dots` so Graphviz can keep the command `dot`.

## Change the source

- Read [internal/config/types.go](internal/config/types.go) before editing
  [manifests/](manifests/). Match the YAML tags and verify every source,
  overlay, template and profile rule on disk, including filename case.
- Keep app settings in `configs/`. Preserve local Zed keys in
  `manifests/dotfiles.yaml`. Keep tokens, credentials and backups out of Git.
- Edit agent instructions, rules and skills in the standalone `dots.rules`
  repository (`dots rules status` / `dots rules save`), not here. Keep private
  subscriptions and credentials in the standalone `dots.values` repository.
  This file governs contributions to the `dot` repository only.
- Check package managers against `internal/apps/installer.go`. Test the
  Windows, Darwin and Linux mappings with `dots bootstrap --dry-run --os <os>`.
- Keep [English](README.md) and [Chinese](README.zh-CN.md) usage in sync.

## Verify changes

Use `just --list` and `just --evaluate` to check recipes. Run `just fmt` for Go
edits, `just check` for lint, tests and vet, and `just doctor` for manifests
and the tracked config scan. Use `just build` to build the native CLI.
Validate both installers with PowerShell's `Parser.ParseFile` and `sh -n`.

Use `dots status`, `dots diff`, `dots rules list`, `dots apps list` and
`dots workspace status` for inspection. Preview `dots pull`, `dots rules sync`,
`dots apps install`, `dots workspace init` and `dots bootstrap` with `--dry-run`
when testing. `dots save` and `dots sync` can commit and push the entire
working tree. Review `git status` and use `dots save --no-commit` for local capture.

## Installing on a new machine

With Git and Go on PATH, the following commands install `dots` and run setup.
Set `DOT_SKIP_BOOTSTRAP=1` in the environment for a binary-only install.

**Windows PowerShell**

```powershell
Invoke-RestMethod https://raw.githubusercontent.com/Zhaoyikaiii/dot/main/scripts/bootstrap.ps1 | Invoke-Expression
```

**macOS and Linux**

```sh
curl -fsSL https://raw.githubusercontent.com/Zhaoyikaiii/dot/main/scripts/bootstrap.sh | sh
```
