# Security policy

## Reporting a vulnerability

Please do not disclose security vulnerabilities in a public issue or pull request.

If GitHub Private Vulnerability Reporting (Security Advisories) is enabled on this repository, submit your report through that private channel. If that feature is not enabled, contact a repository maintainer privately before sharing details publicly.

Do not include credentials, private keys, game binaries, or personal data in a report.

## What to include

- The affected commit SHA or release tag.
- Which part of the repository is affected (runtime packages under `pkg/encoder/`, offline generator under `tools/generator/`, or `.github/workflows/`).
- Minimal reproduction steps and the observed impact.
- Any safe mitigation that has already been tested.

## Module security scope

- **Runtime library (`github.com/arisu-archive/protocol-encoder-go/v2`)**: pure Go packages that perform in-memory lookups on compiled static tables with no native code execution or network I/O.
- **Generator tools (`tools/generator`)**: offline maintainer tooling that maps and executes external ARM64 `libil2cpp.so` binaries inside a patched Unicorn Engine instance. Treat downloaded binaries, offsets, and build inputs as untrusted.

## Disclosure process

Maintainers review private reports on a best-effort basis and will coordinate disclosure after a fix or mitigation is available.
