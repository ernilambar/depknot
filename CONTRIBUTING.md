# Contributing

## Requirements

- Go 1.26 or newer
- [golangci-lint](https://golangci-lint.run) v2.15.0
  (`go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`)
- Apple Silicon macOS 15 or later; the tool refuses to run elsewhere

## Setup

```sh
git clone https://github.com/ernilambar/depknot.git
cd depknot
go mod download
```

## Checks

Run from the repository root. Every command must exit 0 and `gofmt -l .` must
print no files.

```sh
gofmt -l .
go vet ./...
go build ./...
go test -race ./...
golangci-lint run
```

## Tests

- Unit tests never touch the network. Registry responses are replayed with
  `registry.RecordedTransport`; fixtures live in `testdata/registry/` and every
  response URL must be listed in `testdata/registry/index.json`.
- Scan goldens: `testdata/scan/` holds one project per ecosystem. After an
  intentional output change, regenerate with
  `go test ./internal/advisor -run TestScanGolden -update-golden`.
- Live scan (manual, network required):
  `LIVE_SCAN_DIR=/path/to/project go test -tags=live ./internal/advisor -run TestLiveScan -v`

## Code rules

- The tool name lives only in `internal/brand`.
  `TestNameStaysInBrandPackage` fails on any literal outside that package; use
  `brand.Name`, `brand.RepoURL`, and `brand.UserAgent`.
- Read-only by design: no command may install, update, or write project files,
  and there is no config file.
- `unknown` beats a false `available`. Parse failures, auth errors, and
  unreachable registries map to `unknown`.
- JSON schema v1 is frozen. Field names, field order, and `reason_code` values
  are public API; change `testdata/render/document.json` only deliberately.

## Releasing

Tag and push:

```sh
git tag v0.1.0
git push origin v0.1.0
```

`.github/workflows/release.yml` runs GoReleaser v2 on the tag: it builds the
darwin/arm64 binary, writes `checksums.txt`, and publishes the GitHub Release.
Homebrew packaging is maintained outside this repository.

Validate the config and a snapshot build locally before tagging (install
GoReleaser v2 with `brew install goreleaser`):

```sh
goreleaser check
goreleaser release --snapshot --clean
```

## Commits

Plain imperative, capitalized, single-line subject with no body and no
conventional prefixes such as `feat:` or `fix:`. Keep each change scoped to one
concern.
