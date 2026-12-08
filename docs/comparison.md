# Comparison

depknot answers: **what can I update right now, and for everything else, what is
blocking it?**

| Tool | Answers | Overlap |
|---|---|---|
| **depknot** | Which updates are installable, which are cooling down, which need a constraint change, and which are blocked — across Composer and npm/pnpm | — |
| **lockvet** | "Should I merge this lockfile change?" | Low; depknot does no diff review |
| `composer outdated`, `npm outdated` | "What is newer?" for one ecosystem, without blocker explanations | Same data underneath |
| Dependabot / Renovate | Opens update PRs | depknot explains what those PRs can and cannot do |
| `composer audit`, `npm audit` | Vulnerabilities | None |

## What depknot is not

- It does not review lockfile diffs or pull requests.
- It does not score supply-chain risk, inspect install scripts, or check licences.
- It does not run upgrades or write project files. It has no config file.
- It does not check for updates to itself and sends no telemetry.
- It does not support private Composer registries (`repositories`, `auth.json`);
  such packages report `unknown`.
- It answers for direct dependencies; transitive packages appear as blockers and
  in reasons.
