# depknot

Explain which dependency updates are installable, which are cooling down,
which need a constraint change, and which are blocked.

Reads `composer.lock`, `package-lock.json`, and `pnpm-lock.yaml`. Read-only: it
never installs, updates, or writes project files, and has no config file.

## Install

Download the `depknot_<version>_darwin_arm64.tar.gz` archive from
[GitHub Releases](https://github.com/ernilambar/depknot/releases) and put
`depknot` on your `PATH`. Every release publishes `checksums.txt`.

## Requirements

- Apple Silicon (arm64) macOS 15 or later.
- Network access to `repo.packagist.org` and `registry.npmjs.org` for version
  metadata.

## Usage

```sh
depknot            # scan the current directory
depknot [path]     # scan another directory
```

| Flag | Meaning |
|---|---|
| `--json` | Print JSON instead of a table |
| `--package <name>` | Scan one direct dependency |
| `--no-dev` | Skip development dependencies |
| `--warn-newer-than <age>` | Warn about releases newer than this (default `7d`; also `168h`, `2w`) |
| `-v`, `--verbose` | Show every package, warning, and note |
| `-V`, `--version` | Print the version |
| `-h`, `--help` | Show help |

## Verdicts

`available`, `cooldown`, `needs_constraint_change`, `blocked`, `unknown`.

"Available" means the package manager can install it. It does not mean your
code is compatible. Run your tests after updating.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Ran |
| 2 | Tool error (bad flag, no lockfile, failure) |

## Example

```
$ depknot
depknot · package-lock.json · 5 direct deps · 700ms
1 needs constraint change · 4 up to date

package.json
  ✏️ @types/node  24.10.1 → 26.6.11  major
     26.6.11 is outside the current constraint "24.10.1".
```

Up-to-date rows, repeated warnings, and branch-pinned packages are condensed.
Pass `--verbose` to see every one.

## Privacy

Only package names and version queries are sent to `repo.packagist.org` and
`registry.npmjs.org`. No telemetry, no update check, no other network calls.

## Docs

- [Verdicts and reason codes](docs/verdicts.md)
- [Comparison with other tools](docs/comparison.md)

## License

[MIT](LICENSE) © Nilambar Sharma ([nilambar.net](https://nilambar.net/))
