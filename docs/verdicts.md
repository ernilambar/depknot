# Verdicts and reason codes

Verdicts describe installability only. "Available" means the package manager can
install it. It does not mean your code is compatible. Run your tests after
updating.

| Verdict | JSON `status` | Meaning |
|---|---|---|
| ✅ Available | `available` | Fits the current constraint, no conflicts, not gated |
| ⏳ Cooldown | `cooldown` | Installable, but the project's release-age policy blocks it until a date |
| ✏️ Needs constraint change | `needs_constraint_change` | Installable only after editing the manifest |
| ⛔ Blocked | `blocked` | Conflicts with another package or the runtime; the chain is shown |
| ❔ Unknown | `unknown` | The check could not complete (private registry, unparsable constraint, network) |

`unknown` never counts as up to date, and never becomes `available` by guessing.

Go modules use minimum version selection, so they never produce `cooldown`,
`direct_conflict`, `shared_dependency_conflict`, or `peer_conflict`. A newer
major version is a new module path (`/v2`), reported as
`needs_constraint_change` with an import-path note.

## Bump kinds

- 🔴 **Major:** major differs; or major `0` and minor differs; or `0.0.x` and patch differs
- 🟡 **Minor:** same major, minor differs
- 🟢 **Patch:** same major and minor

Pre-releases (`-alpha`, `-beta`, `-rc`, `-dev`) are ignored unless the current
constraint already targets a pre-release channel.

## Reason codes

| `reason_code` | Typical `status` | Meaning |
|---|---|---|
| `fits_constraint` | `available` | Installs inside the current constraint with the locked graph |
| `outside_constraint` | `needs_constraint_change` | A newer version exists but the manifest excludes it |
| `direct_conflict` | `blocked` | Another locked package excludes the candidate |
| `shared_dependency_conflict` | `blocked` | The candidate needs a dependency version another locked package forbids |
| `runtime_php` | `blocked` | Requires a newer PHP or extension than the project allows |
| `runtime_node` | `blocked` | `engines` mismatch while `engine-strict` is enabled; otherwise a warning |
| `runtime_go` | `blocked` | A candidate raises the `go` directive above the local toolchain while `GOTOOLCHAIN=local` |
| `release_age_policy` | `cooldown` | A release-age policy withholds the candidate |
| `release_age_policy_transitive` | `cooldown` | The candidate needs a dependency that a release-age policy withholds |
| `abandoned` | `blocked` | The package is abandoned and the project blocks abandoned packages |
| `peer_conflict` | `blocked` | Peer dependency conflict (npm); a warning under pnpm unless strict peers are enabled |
| `registry_auth_failed` | `unknown` | The registry returned 401 or 403 |
| `registry_unreachable` | `unknown` | The registry could not be reached or returned an error |
| `unparsable_constraint` | `unknown` | A constraint or version could not be parsed |

Warnings (`warnings[]` in JSON) never change the status. They cover items such
as deprecated or abandoned packages, recent releases, uninspected runtimes, and
optional peer requirements.
