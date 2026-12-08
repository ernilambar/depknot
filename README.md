# depknot

Shows which dependency updates you can install now, and what blocks the rest.
Reads `composer.lock`, `package-lock.json`, `pnpm-lock.yaml`, `bun.lock`, and
`go.mod`. Read-only.

## Install

```sh
brew install ernilambar/tap/depknot
```

## Usage

```sh
depknot            # scan the current directory
depknot [path]     # scan another directory
```

| Flag | Meaning |
|---|---|
| `--json` | Print JSON instead of a table |
| `--package <name>` | Scan one direct dependency (exits 2 if it is not one) |
| `--no-dev` | Skip development dependencies |
| `--warn-newer-than <age>` | Warn about releases newer than this (default `7d`; also `168h`, `2w`) |
| `-v`, `--verbose` | Show every package, warning, and note |
| `-V`, `--version` | Print the version |
| `-h`, `--help` | Show help |

Exits 0 on success, 2 on error.

## Example

```
$ depknot
depknot · package-lock.json · 5 direct deps · 700ms
1 needs constraint change · 4 up to date

package.json
  ✏️ @types/node  24.10.1 → 26.6.11  major
     26.6.11 is outside the current constraint "24.10.1".
```

Up-to-date rows and repeated notes are condensed; `--verbose` shows all.

"Available" means the package manager can install it, not that your code is
compatible. Run your tests after updating.

Legacy binary `bun.lockb` files are not read. Migrate one with
`bun install --save-text-lockfile --frozen-lockfile --lockfile-only`.

Docs: [verdicts and reason codes](docs/verdicts.md).

Network calls go only to `repo.packagist.org`, `registry.npmjs.org`, and
`proxy.golang.org` (or your `GOPROXY`). No telemetry.

Go modules have no development dependencies, so `--no-dev` has no effect on
them, and VCS lookups are never performed: `GOPROXY=direct`, `GOPROXY=off`, and
private modules (`GOPRIVATE`/`GONOPROXY`) report `unknown`.

## License

[MIT](LICENSE) © Nilambar Sharma ([nilambar.net](https://nilambar.net/))
