# Contributing

## Prerequisites

- **Go 1.24+** to build `osf`, `osf-run`, and run tests
- **Node.js 22+** and `npm` for `cloudflare-ingress/` and `site/`
- **Terraform or OpenTofu** for validating `infra/terraform/`

## Repository Layout

| Path | Description |
| --- | --- |
| `cmd/osf/`, `cmd/osf-run/` | Operator CLI (`osf`) and privilege-dropping runtime broker (`osf-run`) |
| `internal/` | Core packages: `spec`, `policy`, `secrets`, `harness`, `bootstrap`, `scaffold`, `githubapp` |
| `schemas/` | Canonical JSON Schema Draft 2020-12 definitions for `osfs/0.1` |
| `template/` | Starter factory files embedded into the `osf` binary (`osf init`) |
| `cloudflare-ingress/` | Cloudflare Worker + SQLite `IngressGuardDO` Durable Object (`cf` CLI + Vite) |
| `site/` | Marketing landing page (`open-software-factory.dev`, Vite + Cloudflare Workers Static Assets) |
| `infra/terraform/` | `osf-linux-vm` and `osf-headscale` modules plus `local-vm`, `hetzner`, and `headscale-hetzner` examples |
| `scripts/` | Checksum-verifying POSIX installer (`install.sh`) |
| `.github/workflows/` | CI and tagged GitHub Release automation (`v*`) |
| `tests/security/` | Adversarial security test suite |
| `docs/` | Concepts, setup guides, and specification/CLI references |

## Building and Testing

```bash
make build          # Build static ./bin/osf and ./bin/osf-run for the host OS
make install        # Build and install osf + osf-run into ~/.local/bin (override with PREFIX=...)
make test-all       # Run go vet, Go race tests, Cloudflare Worker & site checks, and Terraform validation
make test-security  # Run the adversarial security suite in tests/security/
make gen-docs       # Regenerate schema tables in docs/ and recompile cloudflare-ingress/src/manifest.json
make check-docs     # Fail if any generated Markdown schema table is out of sync
make build-all      # Cross-compile static CGO_ENABLED=0 binaries (darwin/linux, arm64/amd64)
make fmt            # Format Go source files with gofmt
```

## Pull Requests

1. Run `make test-all` locally before opening or updating a pull request (`go test ./...` automatically verifies generated schema tables, tagged YAML doc examples, `cloudflare-ingress/src/manifest.json` parity, and Markdown links).
2. Run `make gen-docs` whenever you change `schemas/*.schema.json` or `template/` so `docs/spec-reference.md` and `cloudflare-ingress/src/manifest.json` stay synchronized.
3. Add or update adversarial test cases under `tests/security/` for any change affecting trust boundaries, secret scrubbing, or Git push guards.

## Releasing

Tagged `v*` pushes run [.github/workflows/release.yml](./.github/workflows/release.yml), which validates all tests, builds static `CGO_ENABLED=0` binaries for `darwin/arm64`, `darwin/amd64`, `linux/arm64`, and `linux/amd64`, generates `checksums.txt`, and creates the GitHub Release:

```bash
git tag v0.1.0
git push origin v0.1.0
```
