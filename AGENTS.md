# Repository Guidelines

## Overview

Command-line advisor that reads Composer, npm, pnpm, Bun, and Go module manifests and lockfiles plus registry metadata and reports which dependency updates are installable, cooling down, constrained, or blocked. Go 1.26, Cobra CLI, golangci-lint v2, GitHub Actions.

## Setup

Requires Go 1.26 or newer (see `go.mod`). No runtime environment variables, secrets, or external services are needed; tests run offline.

```sh
go mod download
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
```

## Commands

- Build: `go build ./...`
- Test: `go test ./...`
- Typecheck: `go vet ./...`
- Lint: `golangci-lint run`
- Format: `gofmt -w .`
- Format check: `gofmt -l .`
- Markdown format: `npx prettier@3 --write "**/*.md"` after editing any Markdown file
- Changelog: `npx --yes @nilambar/flatlog@3.4.0 <command>` (`bullet`, `release`, `next`, `validate`); needs Node

## Conventions

- **`CHANGELOG.md` is managed by flatlog.** Add entries with `flatlog bullet`, cut versions with `flatlog release`, and run `flatlog validate` before committing. The release workflow publishes `flatlog get-release-notes` output as the GitHub release body.
- **The tool name lives only in `internal/brand`.** Use `brand.Name`, `brand.RepoURL`, and `brand.UserAgent`; never hard-code the name in Go source. `TestNameStaysInBrandPackage` enforces this and exempts only import paths.
- **Read-only by design.** The tool never installs, updates, or writes project files, and has no config file. Do not add mutating commands or runtime writes.
- **`unknown` beats a false `available`.** Map parse failures (`*constraint.ParseError`), auth errors (`registry.IsAuth`), and unreachable registries to `unknown`. `available` means installable, never compatible.
- **JSON schema v1 is not frozen before v1.0.** Change field names, field order, and `reason_code` values deliberately and update `testdata/render/document.json`; never add a `safe` field.
- **Unit tests never touch the network.** Replay registry responses with `registry.RecordedTransport` and fixtures under `testdata/registry/`; add new URLs to `index.json`.

## Quality gate

Run from the repository root in this order. Every command must exit 0, and `gofmt -l .` must print no files.

```sh
gofmt -l .
go vet ./...
go build ./...
go test -race ./...
golangci-lint run
npx prettier@3 --check "**/*.md"
```
