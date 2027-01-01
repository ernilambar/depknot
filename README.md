# depknot

Shows which dependency updates you can install now, and what blocks the rest.

[![Latest release](https://img.shields.io/github/v/release/ernilambar/depknot?label=release&color=blue)](https://github.com/ernilambar/depknot/releases/latest)
[![CI status](https://img.shields.io/github/actions/workflow/status/ernilambar/depknot/ci.yml?branch=main&label=CI)](https://github.com/ernilambar/depknot/actions/workflows/ci.yml)
[![Supported platforms](https://img.shields.io/badge/platform-macOS%2015%2B-blue?logo=apple)](#install)
[![License](https://img.shields.io/github/license/ernilambar/depknot?label=license&color=blue)](LICENSE)

## Features

- Reads `composer.lock`, `package-lock.json`, `pnpm-lock.yaml`, `bun.lock`, and
  `go.mod`.
- Read-only: never installs, updates, or writes project files, and needs no
  config file.
- Reports blocker chains and reason codes, with `--json` for scripting.

## Install

```sh
brew install ernilambar/tap/depknot
```

## Usage

```sh
depknot            # scan the current directory
depknot [path]     # scan another directory
```

| Flag                      | Meaning                                                               |
| ------------------------- | --------------------------------------------------------------------- |
| `--json`                  | Print JSON instead of a table                                         |
| `--package <name>`        | Scan one direct dependency (exits 2 if it is not one)                 |
| `--no-dev`                | Skip development dependencies                                         |
| `--warn-newer-than <age>` | Warn about releases newer than this (default `7d`; also `168h`, `2w`) |
| `-v`, `--verbose`         | Show every package, warning, and note                                 |
| `-V`, `--version`         | Print the version                                                     |
| `-h`, `--help`            | Show help                                                             |

Exits 0 on success, 2 on error. Go modules have no development dependencies, so
`--no-dev` has no effect on them; VCS lookups are never performed, so
`GOPROXY=direct`, `GOPROXY=off`, and private modules (`GOPRIVATE`/`GONOPROXY`)
report `unknown`.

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

## Verdicts

Verdicts describe installability only. "Available" means the package manager can
install it, not that your code is compatible. Run your tests after updating.

| Verdict                    | JSON `status`             | Meaning                                                                         |
| -------------------------- | ------------------------- | ------------------------------------------------------------------------------- |
| ✅ Available               | `available`               | Fits the current constraint, no conflicts, not gated                            |
| ⏳ Cooldown                | `cooldown`                | Installable, but the project's release-age policy blocks it until a date        |
| ✏️ Needs constraint change | `needs_constraint_change` | Installable only after editing the manifest                                     |
| ⛔ Blocked                 | `blocked`                 | Conflicts with another package or the runtime; the chain is shown               |
| ❔ Unknown                 | `unknown`                 | The check could not complete (private registry, unparsable constraint, network) |

`unknown` never counts as up to date, and never becomes `available` by guessing.

Go modules use minimum version selection, so they never produce `cooldown`,
`direct_conflict`, `shared_dependency_conflict`, or `peer_conflict`. A newer
major version is a new module path (`/v2`), reported as
`needs_constraint_change` with an import-path note.

### Bump kinds

- 🔴 **Major:** major differs; or major `0` and minor differs; or `0.0.x` and patch differs
- 🟡 **Minor:** same major, minor differs
- 🟢 **Patch:** same major and minor

Pre-releases (`-alpha`, `-beta`, `-rc`, `-dev`) are ignored unless the current
constraint already targets a pre-release channel.

### Reason codes

| `reason_code`                   | Typical `status`          | Meaning                                                                                   |
| ------------------------------- | ------------------------- | ----------------------------------------------------------------------------------------- |
| `fits_constraint`               | `available`               | Installs inside the current constraint with the locked graph                              |
| `outside_constraint`            | `needs_constraint_change` | A newer version exists but the manifest excludes it                                       |
| `direct_conflict`               | `blocked`                 | Another locked package excludes the candidate                                             |
| `shared_dependency_conflict`    | `blocked`                 | The candidate needs a dependency version another locked package forbids                   |
| `runtime_php`                   | `blocked`                 | Requires a newer PHP or extension than the project allows                                 |
| `runtime_node`                  | `blocked`                 | `engines` mismatch while `engine-strict` is enabled; otherwise a warning                  |
| `runtime_go`                    | `blocked`                 | A candidate raises the `go` directive above the local toolchain while `GOTOOLCHAIN=local` |
| `release_age_policy`            | `cooldown`                | A release-age policy withholds the candidate                                              |
| `release_age_policy_transitive` | `cooldown`                | The candidate needs a dependency that a release-age policy withholds                      |
| `abandoned`                     | `blocked`                 | The package is abandoned and the project blocks abandoned packages                        |
| `peer_conflict`                 | `blocked`                 | Peer dependency conflict (npm); a warning under pnpm unless strict peers are enabled      |
| `registry_auth_failed`          | `unknown`                 | The registry returned 401 or 403                                                          |
| `registry_unreachable`          | `unknown`                 | The registry could not be reached or returned an error                                    |
| `unparsable_constraint`         | `unknown`                 | A constraint or version could not be parsed                                               |

Warnings (`warnings[]` in JSON) never change the status. They cover items such
as deprecated or abandoned packages, recent releases, uninspected runtimes, and
optional peer requirements.

## Notes

Legacy binary `bun.lockb` files are not read. Migrate one with
`bun install --save-text-lockfile --frozen-lockfile --lockfile-only`.

Network calls go only to `repo.packagist.org`, `registry.npmjs.org`, and
`proxy.golang.org` (or your `GOPROXY`). No telemetry.

## License

[MIT](LICENSE) © Nilambar Sharma ([nilambar.net](https://nilambar.net/))
