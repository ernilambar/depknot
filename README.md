# depknot

Explain which dependency updates are installable, which are cooling down,
which need a constraint change, and which are blocked.

Reads `composer.lock`, `package-lock.json`, and `pnpm-lock.yaml`. Read-only: it
never installs, updates, or writes project files, and has no config file.

## Requirements

- Apple Silicon (arm64) macOS 15 or later.
- Network access to `repo.packagist.org` and `registry.npmjs.org` for version
  metadata.

## Usage

```sh
depknot                 # scan the current directory
depknot scan [path]     # scan another directory
```

| Flag | Meaning |
|---|---|
| `--format table\|json` | Output format (default `table`) |
| `--status <list>` | Show only these verdicts |
| `--bump <list>` | Show only `major`, `minor`, or `patch` updates |
| `--package <name>` | Scan one direct dependency |
| `--prod-only` | Skip development dependencies |
| `--advisory-age <age>` | Warn about releases newer than this (`7d`, `168h`) |
| `--all` | Do not cap rows |
| `--fail-on <list>` | Exit 1 when a displayed package matches |

List flags accept comma-separated values or repeats. `--fail-on` applies to the
displayed (filtered) set.

## Verdicts

`available`, `cooldown`, `needs_constraint_change`, `blocked`, `unknown`.

"Available" means the package manager can install it. It does not mean your
code is compatible. Run your tests after updating.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Ran; nothing matched `--fail-on` |
| 1 | Ran; a displayed package matched `--fail-on` |
| 2 | Tool error (bad flag, no lockfile, failure) |

## License

[MIT](LICENSE) © Nilambar Sharma ([nilambar.net](https://nilambar.net/))
