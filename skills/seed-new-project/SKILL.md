---
name: seed-new-project
description: >-
  Bootstrap a new cross-platform Go + React desktop application from the
  personal `Zhaoyikaiii/seed` MyGo starter (Ent + pure-Go SQLite + native
  vibrancy split-view UI + MyGo i18n + GitHub release-tag self-updater +
  dual-OS Release CI). Use when the user asks to create, scaffold, or start a
  new desktop app / personal project from `seed`, or initialize/rename a cloned
  `seed` template.
---

# Bootstrap a New Desktop App from `seed`

Create a ready-to-develop MyGo + Ent + SQLite + React desktop repository from
`Zhaoyikaiii/seed` (local mirror: `D:\workspace\seed`).

## 1. Confirm Missing Inputs

Do not guess project identity. Only ask for fields the user has not already
specified:

1. **Display name** — e.g. `Focus Notes` (must also be a valid Windows filename).
2. **Slug & destination** — defaults to `D:\workspace\<slug>` and GitHub repo
   `Zhaoyikaiii/<slug>` (`--private` by default unless the user asks for
   `--public` or local-only).
3. **Identifier** — reverse-DNS identifier, default `dev.zhaoyikai.<slug>`.
4. **Sample task module** — keep `internal/tasks` & `ent/schema/task.go` as a
   working reference (Recommended) or strip to a clean blank workspace.

## 2. Create the Repository

### Option A: GitHub Template (default when creating a remote repo)

Check whether `Zhaoyikaiii/seed` is already enabled as a GitHub Template:

```powershell
gh api repos/Zhaoyikaiii/seed --jq .is_template
```

- If `false`, confirm with the user and enable it once:
  ```powershell
  gh repo edit Zhaoyikaiii/seed --enable-template
  ```
- Create and clone under `D:\workspace`:
  ```powershell
  gh repo create Zhaoyikaiii/<slug> --template Zhaoyikaiii/seed --private --clone
  cd D:\workspace\<slug>
  ```

### Option B: Local-only (no remote yet, or offline)

Clone `D:\workspace\seed` or copy tracked files via `git archive`, then start a
fresh Git history:

```powershell
mkdir D:\workspace\<slug>
git -C D:\workspace\seed archive HEAD | tar -x -C D:\workspace\<slug>
cd D:\workspace\<slug>
git init -b main
```

## 3. Setup and Rename with `just init`

Run all commands from the new repository root (Just enforces `CGO_ENABLED=0`):

```powershell
just setup
just doctor
just init "<Display Name>" "github.com/Zhaoyikaiii/<slug>" "<identifier>" --dry-run
```

Verify the dry-run output lists the expected `Repo`, database names
(`<slug>.db`, `<slug>-dev.db`), env prefix (`<SLUG>_DB_PATH`,
`<SLUG>_UPDATE_REPO`), and installer scripts (`scripts/install.ps1`,
`scripts/install.sh`). Pass `--repo owner/repo` if releases live in a different
GitHub repository.

Apply the rename and regenerate all outputs:

```powershell
just init "<Display Name>" "github.com/Zhaoyikaiii/<slug>" "<identifier>"
just generate
go mod tidy
just check
```

## 4. Optional First-Day Customizations

- **App icon**: Remind the user to replace `resources/icon.png` with a 256×256
  PNG icon when ready.
- **Strip sample CRUD (only if requested)**: Remove `ent/schema/task.go`,
  `internal/tasks/`, and the task UI/tests, add the user's first domain entity
  or empty workspace, then run `just generate` and `just check`.
- **Clean build check**: Run `just build` to confirm the renamed native binary
  packages cleanly (`build/windows-amd64/<Display Name>.exe`).

## 5. Initial Commit & Push

Stage all files (including regenerated `ent/`, `locales/catalog_gen.go`,
`frontend/src/api/generated.ts`, and `frontend/src/api/locales.ts`), commit with
a Conventional Commit so all `prek` hooks run, and verify zero generated drift:

```powershell
git add -A
git commit -m "chore: bootstrap <slug> from seed"
just verify-generated
```

Ask before pushing if a remote was not explicitly requested; otherwise push:

```powershell
git push -u origin main
```

## Day-2 Command Cheatsheet & Guardrails

| Task | Command |
| --- | --- |
| Live desktop dev window | `just dev` |
| Preview Chinese / pseudo-locale | `go tool mygo dev -lang zh-Hans` / `-lang en-XA` |
| Isolated data/log profile | `<App>.exe -profile ./tmp-profile` |
| After editing `ent/schema/` | `just generate` |
| After editing Go IPC methods/events | `just bindings` |
| After editing `locales/*.json` | `just lint-i18n` then `just generate` |
| Format + full verification | `just fmt` then `just check` |
| Build for current OS | `just build` (or `just build-for <os/arch>`) |
| Preview notes / local release check | `just changes` / `just release v0.1.0` |
| Publish dual-OS GitHub Release | `git tag -a v0.1.0 -m "v0.1.0" && git push origin v0.1.0` |

### Non-Negotiable Invariants

- Never hand-edit generated files: `ent/` (except `ent/generate.go` and
  `ent/schema/`), `locales/catalog_gen.go`, `frontend/src/api/generated.ts`, and
  `frontend/src/api/locales.ts`.
- Keep `github.com/egoist/mygo` in `go.mod` and `mygo-runtime` in
  `frontend/package.json` pinned to the exact same version (`just lint-versions`).
- Keep `CGO_ENABLED=0` and never point tests at user data directories.
- Backport reusable desktop foundation fixes to `Zhaoyikaiii/seed`; keep
  app-specific business logic out of the starter.
