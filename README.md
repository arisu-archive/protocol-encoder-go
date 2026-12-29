<div align="center">

# Protocol Encoder

[![Arona Version](https://img.shields.io/badge/dynamic/regex?url=https%3A%2F%2Fraw.githubusercontent.com%2Farisu-archive%2Fprotocol-encoder-go%2Frefs%2Fheads%2Fmaster%2Fpkg%2Fencoder%2Farona%2Ftable_gen.go&search=tablegen-version%3A%20%28%5B0-9.%5D%2B%29&replace=v%241&style=for-the-badge&logo=data%3Aimage%2Fsvg%2Bxml%3Bbase64%2CPHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAyNCAyNCIgZmlsbD0ibm9uZSIgc3Ryb2tlPSIjZmZmIiBzdHJva2Utd2lkdGg9IjIiPjxjaXJjbGUgY3g9IjEyIiBjeT0iMTIiIHI9IjkiLz48cGF0aCBkPSJNMyAxMmgxOE0xMiAzYzQgNSA0IDEzIDAgMThNMTIgM2MtNCA1LTQgMTMgMCAxOCIvPjwvc3ZnPg%3D%3D&label=Arona&color=00ADD8)](pkg/encoder/arona/table_gen.go) [![Plana Version](https://img.shields.io/badge/dynamic/regex?url=https%3A%2F%2Fraw.githubusercontent.com%2Farisu-archive%2Fprotocol-encoder-go%2Frefs%2Fheads%2Fmaster%2Fpkg%2Fencoder%2Fplana%2Ftable_gen.go&search=tablegen-version%3A%20%28%5B0-9.%5D%2B%29&replace=v%241&style=for-the-badge&logo=data%3Aimage%2Fsvg%2Bxml%3Bbase64%2CPHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCAyNCAyNCIgZmlsbD0ibm9uZSIgc3Ryb2tlPSIjZmZmIiBzdHJva2Utd2lkdGg9IjIiPjxwYXRoIGQ9Ik0zIDVoN3YxMGMwIDMtMiA0LTQgNHMtNC0xLTQtNE0xNCAxOVY1aDRjMyAwIDQgMiA0IDRzLTEgNC00IDRoLTQiLz48L3N2Zz4%3D&label=Plana&color=7d3cc8)](pkg/encoder/plana/table_gen.go)
[![Test](https://img.shields.io/github/actions/workflow/status/arisu-archive/protocol-encoder-go/test.yml?branch=master&style=for-the-badge&logo=github&label=Test)](https://github.com/arisu-archive/protocol-encoder-go/actions/workflows/test.yml) [![Latest Release](https://img.shields.io/github/v/release/arisu-archive/protocol-encoder-go?style=for-the-badge&logo=github&label=Release)](https://github.com/arisu-archive/protocol-encoder-go/releases)
[![Go Reference](https://img.shields.io/badge/Go-Reference-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://pkg.go.dev/github.com/arisu-archive/protocol-encoder-go/v2)

**Pure Go protocol encoders for the Nexon and Japanese Yostar versions of Blue Archive.**

[Features](#features) • [Installation](#installation) • [Quick start](#quick-start) • [Encoding behavior](#encoding-behavior) • [Updating generated tables](#updating-generated-tables) • [Documentation](#documentation) • [Testing](#testing) • [Related projects](#related-projects) • [License](#license)

</div>

---

## Features

- Separate typed encoders for the Nexon (`arona`) and Japanese Yostar (`plana`) clients.
- Pure Go runtime with no Unicorn Engine, native library, or `libil2cpp.so` dependency.
- Generated lookup tables derived from each game's latest dispatcher implementation.
- CRC-aware encoding with behavior verified across every generated protocol and route.
- Automatic pass-through for protocols absent from the generated override table.
- Manual table-update workflow to regenerate, verify, test, and open pull requests when eligible game client updates are available.

## Installation

Install the latest release with Go modules (requires Go 1.25.0 or later):

```bash
go get github.com/arisu-archive/protocol-encoder-go/v2@latest
```

Choose the encoder and protocol package for the matching game service:

| Service | Encoder | Protocol definitions |
| --- | --- | --- |
| Nexon | `github.com/arisu-archive/protocol-encoder-go/v2/pkg/encoder/arona` | `github.com/arisu-archive/arona-protos/protos` |
| Japanese Yostar | `github.com/arisu-archive/protocol-encoder-go/v2/pkg/encoder/plana` | `github.com/arisu-archive/plana-protos/protos` |

Because your code also imports the typed protocol package(s) for the service(s) you use, run `go mod tidy` after adding the imports below so `go.mod` and `go.sum` record the protocol module entries before running or building.

## Quick start

Encode protocol identifiers using the package for the target service:

```go
package main

import (
	"fmt"

	aronaprotos "github.com/arisu-archive/arona-protos/protos"
	planaprotos "github.com/arisu-archive/plana-protos/protos"
	"github.com/arisu-archive/protocol-encoder-go/v2/pkg/encoder/arona"
	"github.com/arisu-archive/protocol-encoder-go/v2/pkg/encoder/plana"
)

func main() {
	crc := uint32(0x12345678)

	nexonValue := arona.Encode(aronaprotos.Protocol_Account_Auth, crc)
	japanValue := plana.Encode(planaprotos.Protocol_Account_Auth, crc)

	fmt.Println(nexonValue, japanValue)
}
```

In a fresh Go module, reconcile `go.mod` and `go.sum` for the imported protocol packages and run the example:

```bash
go mod tidy
go run .
```

The protocol argument is intentionally typed by the corresponding generated protocol package, preventing accidental use of identifiers from the other service.

## Encoding behavior

`Encode` selects a generated value using the protocol identifier and `crc % 99`. CRC values with the same remainder therefore produce the same encoded value.

If a protocol is absent from the generated override table, `Encode` returns its `uint32` representation unchanged. This mirrors the game library's dispatcher behavior and allows newly introduced identity-mapped protocols to pass through safely.

The generated tables are compiled into the packages and are safe to use concurrently. Runtime consumers do not load game binaries or invoke Unicorn Engine.

## Updating generated tables

The [table update workflow](.github/workflows/bump.yml) is triggered manually via `workflow_dispatch`. Maintainers can target both packages (`go_package: all`, default) or a single package (`arona` or `plana`) with optional exact `version` and `protos_version` inputs.

For each selected target, the workflow first checks `offset.txt` for the resolved client version:

- **Valid offset**: downloads `libil2cpp.so`, optionally updates the matching `*-protos` module in both `go.mod` and `tools/go.mod`, regenerates and verifies the affected table, and runs the runtime package and generator tests.
- **Empty or whitespace-only offset (automatic version)**: marks the target as skipped (`skip=true`) and exits cleanly without downloading `libil2cpp.so` or running table generation.
- **Empty or whitespace-only offset (explicit `version`)**: fails the job with an empty dispatcher offset error.

Only targets with a valid offset whose regeneration, verification, and tests succeed — and that produce repository changes — proceed to open or update a pull request.

Table generation lives in the separate `tools` Go module. Unlike the runtime packages, the generator builds the repository's patched Unicorn Engine submodule to execute the ARM64 dispatcher in a controlled environment. Maintainers with the expected inputs under `libraries/com.nexon.bluearchive` or `libraries/com.YostarJP.BlueArchive` (`libil2cpp.so`, `offset.txt`, and `version.txt`) can regenerate or verify tables with [Task](https://taskfile.dev/):

```bash
task generate:arona
task generate:plana
task check:generated
```

To verify a single table without rewriting it, run `task check:arona` or `task check:plana`.

Generated files include the source client version, library digest, dispatcher offset, protocol-set digest, and table-body digest for reproducibility and cache validation. Do not edit them manually.

## Documentation

Browse the package references on pkg.go.dev:

- [`encoder/arona`](https://pkg.go.dev/github.com/arisu-archive/protocol-encoder-go/v2/pkg/encoder/arona) for the Nexon client.
- [`encoder/plana`](https://pkg.go.dev/github.com/arisu-archive/protocol-encoder-go/v2/pkg/encoder/plana) for the Japanese Yostar client.

Repository documentation:

- [Documentation index](docs/README.md)
- [Architecture](ARCHITECTURE.md)
- [Contributing and local setup](CONTRIBUTING.md)
- [Security policy](SECURITY.md)

## Testing

Development, formatting, linting, vetting, testing, and table generation are managed by `Taskfile.yml` (which replaces the former `Makefile`; external scripts calling `make` should switch to the corresponding `task` commands).

Verify your local Go and pinned tool versions, install Git hooks, and run the runtime checks:

```bash
task doctor
task hooks:install
task ci
```

Common runtime and maintenance tasks:

```bash
task test:race    # Run runtime unit tests with -race and -shuffle=on
task vet          # Vet root and tools modules (default + integration tags)
task vet:cross    # Cross-platform Windows vet for the runtime module
task fmt          # Format Go files across root and tools (gci + gofumpt)
task lint         # Verify .golangci.yml and lint root and tools modules
task vulncheck    # Run govulncheck against root and tools modules
```

Generator builds and tests additionally require CMake, Ninja, `pkg-config` (or a `pkgconf` package providing it), a C compiler, and the initialized `unicorn` submodule (runtime library consumers remain pure Go and do not need these):

```bash
task test:tools   # Build patched Unicorn and run tools unit tests
task tools:ci     # Build, link, vet, mod-check, and race-test the tools module
task verify       # Run runtime test, test:race, vet, and test:tools
```

Pinned repository tools (`task`, `golangci-lint`, `lefthook`, `editorconfig-checker`, `pinact`) are expected as official precompiled binaries on `PATH` (or overridden via Task variables such as `task lint GOLANGCI_LINT=/path/to/golangci-lint`). See [CONTRIBUTING.md](CONTRIBUTING.md) for the full pinned version list and setup instructions.

## Related projects

- [`arona-protos`](https://github.com/arisu-archive/arona-protos) provides Nexon protocol identifiers and models.
- [`plana-protos`](https://github.com/arisu-archive/plana-protos) provides Japanese Yostar protocol identifiers and models.

## License

See [LICENSE](LICENSE) for the repository license terms, and [NOTICE](NOTICE) for notices covering adapted repository tooling configurations.
