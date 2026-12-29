# Contributing

## Prerequisites and setup

1. **Install Go** matching the repository modules:
   - Root module (`go.mod`): `go 1.25.0`, `toolchain go1.26.2`.
   - Tools module (`tools/go.mod`): `go 1.25.0`.
   - `Taskfile.yml` enforces `GOTOOLCHAIN=local GOWORK=off GOFLAGS=-mod=readonly` so commands never switch toolchains or silently edit module files.
2. **Install pinned precompiled tools** on `PATH` (verify SHA-256 checksums against official upstream release archives). Precompiled binaries are used because building these tool modules from source requires a newer Go toolchain than `go.mod`:

| Tool | Pinned version | Task override variable |
| --- | --- | --- |
| `task` | `v3.55.0` | `TASK` |
| `golangci-lint` | `v2.16.0` | `GOLANGCI_LINT` |
| `lefthook` | `v2.3.3` | `LEFTHOOK` |
| `editorconfig-checker` | `v3.11.3` | `EDITORCONFIG_CHECKER` |
| `pinact` | `v3.10.1` | `PINACT` |

The remaining pinned tools (`govulncheck` `v1.11.0`, `actionlint` `v1.7.12`, `gitleaks` `v8.30.1`) run via `go run ...@version` using the local Go module cache first.

To point a single command at a specific binary without changing `PATH`, override its Task variable:

```bash
task lint GOLANGCI_LINT=/path/to/golangci-lint
```

3. **Verify tools and install Git hooks**:

```bash
task doctor
task hooks:install
```

4. **Native build prerequisites** (for `tools` builds, generator tests, and table updates):
   - Initialize the submodule: `git submodule update --init --recursive`
   - Install `cmake`, `ninja`, `pkg-config` (or a `pkgconf` package providing the `pkg-config` executable), and a C compiler.
   - Note: `task lint` and `task vet` also check the `tools` module and require a C compiler on the host for CGO type-checking, though they do not require building Unicorn. Pure Go runtime consumers do not need Unicorn or any native toolchain.

## Common tasks

| Command | Purpose |
| --- | --- |
| `task doctor` | Print and verify active Go and pinned repository tool versions |
| `task build` | Build every package in the runtime module |
| `task fmt` / `task fmt:check` | Format (`gci` + `gofumpt`) or verify Go formatting |
| `task lint` | Verify `.golangci.yml` and lint root and `tools` (default + `integration` tags) |
| `task vet` / `task vet:cross` | Run `go vet` across root and `tools`, and Windows cross-vet for root |
| `task test` / `task test:race` | Run runtime unit tests (plain or with `-race -shuffle=on`) |
| `task mod:check` / `task tidy` | Verify module metadata (read-only) or run `go mod tidy` on root and `tools` |
| `task ci` (alias `task check`) | Run the full local verification suite |
| `task vulncheck` | Run `govulncheck` across root and `tools` modules |
| `task test:tools` / `task tools:ci` | Build patched Unicorn and run generator tests or full tools CI checks |
| `task generate:arona` / `task generate:plana` | Regenerate a table from inputs under `libraries/` |
| `task check:arona` / `task check:plana` / `task check:generated` | Recompute and verify checked-in tables without modifying them |
| `task verify` | Run `test`, `test:race`, `vet`, and `test:tools` |

## Guidelines before opening a pull request

1. **Keep tool versions pinned only in `Taskfile.yml`** so local runs, Lefthook hooks, and CI stay aligned.
2. **Keep both Go modules consistent**:
   - Keep `arona-protos` and `plana-protos` versions synchronized between `go.mod` and `tools/go.mod`.
   - Do not upgrade `go` or `toolchain` directives unless explicitly planned.
   - Run `task tidy` when dependencies change, then confirm `task mod:check` passes.
3. **Never edit generated tables manually**: regenerate `pkg/encoder/arona/table_gen.go` or `pkg/encoder/plana/table_gen.go` via `task generate:arona` or `task generate:plana` and verify with `task check:generated`.
4. **Keep `Taskfile.yml` cross-platform** across Linux, macOS, and Windows.
5. **Run verification before opening a PR**:
   - Run `task ci` (and `task vulncheck` when online).
   - Run `task tools:ci` when changing `tools/`, `.patches/`, `scripts/apply_patch.sh`, or generator tasks.
6. **Use Conventional Commits** (for example, `feat(arona): ...`, `fix(generator): ...`, `docs: ...`) so Release Please can generate changelogs and releases accurately.

## Git hooks

`task hooks:install` configures Lefthook across five lifecycle stages:

- `pre-commit` (parallel): whitespace and merge-conflict check (`git diff --cached --check`), >1 MiB staged file guard (`task files:size:check`), `gitleaks` staged secret scan, `.editorconfig` check on staged files, staged Go formatting check, `task vet`, full-tree `task lint` (root + `tools`), `task mod:check` (root + `tools`), `.golangci.yml` / `lefthook.yml` validation, and `actionlint` / `pinact` workflow checks.
- `commit-msg`: Conventional Commits format validation via `task commit-msg`.
- `pre-push` (parallel): full local CI gate (`build`, `fmt:check`, `vet`, `vet:cross`, `lint`, `mod:check`, `hooks:check`, `editorconfig:check`, `actions:lint`, `actions:pin:check`, `secrets:check`, `test:race`).
- `post-merge` / `post-checkout`: runs `go mod download` for the root module and/or `tools` module whenever `go.mod`, `go.sum`, `tools/go.mod`, or `tools/go.sum` changes. A new worktree skips it and Go downloads modules on demand.

`git commit` fails while `task lint` reports findings. Because `task lint` inspects the working tree whenever Go files, module files, or `.golangci.yml` are staged, unfinished unstaged edits can also block a commit. Stash unstaged work with `git stash push --keep-index --include-untracked`, commit, then restore it with `git stash pop`. Merge commits and rebases skip `pre-commit`, while `pre-push` still checks them.
