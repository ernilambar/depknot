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

## Manual testing

Unit tests replay recorded responses and never touch the network. Manual
testing runs the real CLI against live registries; do it before a release or
after changing scan, filter, or render code.

Build a binary first:

```sh
go build -o /tmp/depknot ./cmd/depknot
/tmp/depknot --version
```

Scan each bundled fixture (network required). Every command should print a
summary line and a package table, then exit 0:

```sh
/tmp/depknot scan testdata/scan/npm
/tmp/depknot scan testdata/scan/pnpm
/tmp/depknot scan testdata/scan/composer
```

Live versions drift, so table output may differ from
`testdata/scan/golden/*.table`; the shape (summary, ecosystem heading, rows,
verdict symbols) should match.

Exercise the flags against the npm fixture:

```sh
/tmp/depknot scan testdata/scan/npm --format json | jq .
/tmp/depknot scan testdata/scan/npm --status available
/tmp/depknot scan testdata/scan/npm --bump major
/tmp/depknot scan testdata/scan/npm --package <name>
/tmp/depknot scan testdata/scan/npm --prod-only
/tmp/depknot scan testdata/scan/npm --all
/tmp/depknot scan testdata/scan/npm --advisory-age 30d
/tmp/depknot scan testdata/scan/npm --fail-on available; echo "exit=$?"
```

Expected: JSON parses with `jq`; filters show only matching rows; `--package`
with a name from `package.json` shows that row alone (an unknown name yields an
empty result and exits 0); `--fail-on available` exits 1 when any displayed row
is `available`, else 0.

Check the error paths (each exits 2):

```sh
/tmp/depknot scan /tmp            # no supported manifest and lockfile
/tmp/depknot --format yaml        # unsupported format
/tmp/depknot --status nope        # unknown verdict
/tmp/depknot --advisory-age 0d    # non-positive age
```

Finally, scan a real project over the network:

```sh
LIVE_SCAN_DIR=/path/to/project go test -tags=live ./internal/advisor -run TestLiveScan -v
```

A successful run logs package counts per verdict and fails when the scan finds
no direct dependencies.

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
