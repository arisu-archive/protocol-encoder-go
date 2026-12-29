# Architecture

Protocol Encoder separates its pure Go runtime library from its native CGO table generator using two Go modules. Runtime consumers import `/v2` packages backed by compiled static tables, while maintainers run the offline `tools` module to extract and verify those tables against ARM64 game libraries.

## Module boundary

| Module | Path | Go directive | Purpose | Native / CGO deps |
| --- | --- | --- | --- | --- |
| Runtime library | `go.mod` (`github.com/arisu-archive/protocol-encoder-go/v2`) | `go 1.25.0` (`toolchain go1.26.2`, `retract v2.0.0`) | Pure Go `arona` and `plana` encoders for downstream callers | None |
| Generator tools | `tools/go.mod` (`github.com/arisu-archive/protocol-encoder-go/tools`) | `go 1.25.0` | Offline table extraction and verification CLI (`tools/generator`) | Patched `unicorn` submodule (CGO, CMake, Ninja, `pkg-config` / `pkgconf`, C compiler) |

Running `go list ./...` at the repository root only resolves the runtime packages (`pkg/encoder/arona` and `pkg/encoder/plana`). The `tools` module is isolated under `tools/` so runtime consumers never pull Cobra, Unicorn bindings, or CGO requirements.

## Runtime encoding

- `pkg/encoder/arona/encode.go` and `pkg/encoder/plana/encode.go` each expose `Encode(protocol protos.Protocol, crc uint32) uint32`.
- Each package accepts only its matching protocol type (`arona-protos` or `plana-protos`), preventing accidental cross-service protocol identifiers at compile time.
- Lookup selects `row[crc%99]` from the package's generated `protocolTable` (`routeCount = 99`).
- Protocols absent from `protocolTable` pass through unchanged as `uint32(protocol)`.
- Generated tables (`table_gen.go`) are immutable after compilation and safe for concurrent reads.

## Table generation and verification

Table generation is driven by `tools/generator` (`protocol-tablegen`):

1. **Unicorn preparation**: `scripts/apply_patch.sh` idempotently applies patches under `.patches/` (such as `.patches/0001-fix-windows-memory-alloc.patch`) to the `unicorn` submodule, and `task unicorn:build` compiles the AArch64 shared library with CMake, Ninja, `pkg-config` (or `pkgconf`), and a C compiler into `cmake-build-unicorn/`.
2. **Input loading**: The generator reads `libil2cpp.so`, `offset.txt` (dispatcher virtual address), and `version.txt` from `libraries/com.nexon.bluearchive` (Arona) or `libraries/com.YostarJP.BlueArchive` (Plana).
3. **ARM64 emulation**: `tools/generator` maps ELF load segments at their virtual addresses inside Unicorn Engine and evaluates the dispatcher across all 99 routes for every protocol ID from the corresponding `*-protos` package.
4. **Deterministic rendering and cache validation**: `table_gen.go` embeds metadata headers (`tablegen-package`, `tablegen-version`, `tablegen-library-sha256`, `tablegen-offset`, `tablegen-protocol-sha256`, `tablegen-format-version`, and `tablegen-body-sha256`) and is written atomically.
   - Standard generation (`task generate:arona`, `task generate:plana`) skips emulation when the existing file's metadata prefix and body digest already match.
   - Verification mode (`--check` via `task check:arona`, `task check:plana`, or `task check:generated`) always recomputes the table and compares the rendered output byte-for-byte against the checked-in file.
5. **Cross-module protocol sync**: The root module and `tools` module declare their own `arona-protos` and `plana-protos` dependencies. `tablegen-protocol-sha256` and package tests detect drift between generated tables and protocol definitions.

## Tooling, hooks, and CI boundaries

| Surface | Entrypoint | Responsibility |
| --- | --- | --- |
| Task runner | `Taskfile.yml` | Single source of truth for pinned tool versions, formatting, linting, vetting, tests, Unicorn builds, and table generation/verification |
| Linter & formatter | `.golangci.yml` | Shared `golangci-lint` v2 rules, `gci`, and `gofumpt` across root and `tools` (excluding `unicorn/`, `cmake-build-*`, `libraries/`, and generated files where configured) |
| Git hooks | `lefthook.yml` | Local `pre-commit`, `commit-msg`, `pre-push`, `post-merge`, and `post-checkout` checks wired through `Taskfile.yml` |
| Continuous integration | `.github/workflows/test.yml` | Runs `task ci` across Linux, macOS, and Windows plus native `task tools:ci` on Linux with `tools/go.mod` and submodules; never downloads game binaries or regenerates tables |
| Table updates | `.github/workflows/bump.yml` | Manual `workflow_dispatch` workflow that checks `offset.txt` (skipping empty offsets on automatic versions and failing on explicit versions), downloads `libil2cpp.so` for valid offsets, optionally bumps `*-protos` in both modules, runs `task generate:arona` / `task generate:plana`, `task check:arona` / `task check:plana`, and tests, and opens a PR only for eligible verified changes |
| Releases | `.github/workflows/release-please.yml` | Validates `go.mod` major version path against `.release-please-manifest.json` and runs Release Please (`vX.Y.Z` root tags) |
