---
name: gh-merge
description: Merge all open GitHub pull requests in a repo, or across every repo of a user or org, with the `gh merge` CLI. Use when asked to merge open PRs, merge Dependabot PRs, clear a PR backlog, or turn on auto-merge for many PRs.
---

# gh-merge

`gh merge` is a gh CLI extension that merges every open pull request GitHub can merge. It skips drafts and ignores optional CI failures. GitHub enforces required checks and reviews.

Install it with `gh extension install Gitguy268/gh-merge`. You need gh logged in (`gh auth status`).

## Always preview first

Merging can't be undone. Run a dry run, show the user the list, and wait for them to agree before merging.

```sh
gh merge --dry-run --json                 # current repo
gh merge --all --dry-run --json           # every repo the user owns
gh merge --owner ORG --dry-run --json     # every repo of an org
```

Once the user agrees, run the same command with `--yes` in place of `--dry-run`.

For continuous mode, preview with `gh merge --all --auto --dry-run --json` or use the requested repo and filters. Get explicit agreement to include newly opened matching PRs before replacing `--dry-run` with `--yes`. A preview is always one read-only pass. Without `--auto`, the command makes one pass over up to 100 PRs per repo by default.

With `--auto`, the default is all matching PRs. An explicit `--limit` caps distinct matches per repo across the run. It refreshes after productive rounds and retries every 30 seconds when blocked. It stops when clear, only drafts remain or ten minutes pass without a merge. Only use `--rebase-dependabot` when requested. It posts one comment per conflicted Dependabot PR per run.

Several repos are merged at the same time, so progress lines from different repos can mix. PRs in one repo merge one at a time. A GitHub rate limit stops the run and leaves the rest as `skipped` with `not attempted: rate limited`. Wait before running it again.

Report each PR's final outcome once. `merged` means completed. `auto-merge` means pending on GitHub and can still complete after exit.

When there's no terminal (an agent, CI or a pipe), `gh merge` never prompts. Without `--yes` it only prints the plan and exits with 2.

## Useful flags

| Flag | Effect |
| --- | --- |
| `-R owner/name` | target one repo |
| `--author app/dependabot` | only PRs by this author (repeatable) |
| `--label NAME` | only PRs with this label (repeatable, all must match) |
| `--base main` | only PRs into this branch |
| `-m squash\|merge\|rebase` | merge method (default: the repo's allowed one, squash first) |
| `--auto` | retry matching PRs and monitor GitHub auto-merge |
| `-d` | delete the head branch after merging |
| `--rebase-dependabot` | comment `@dependabot rebase` on conflicted Dependabot PRs |
| `--json` | machine-readable output |

## Reading the result

The JSON has `results[]`, and each result has `repo`, `number`, `title`, `url`, `action` and `reason`. The `action` is one of `would-merge`, `would-skip`, `merged`, `auto-merge`, `skipped` or `failed`. `totals` holds the counts.

Exit codes:
- 0: done, or nothing to do
- 1: error
- 2: nothing merged because there was no `--yes`, or the user said no
- 3: some PRs are pending, skipped or failed (drafts don't count)

Merging one PR can put the next one into conflict. When that happens, tell the user which PRs were left, and suggest `--rebase-dependabot` for Dependabot PRs.

## If your harness blocks the merge

Some agent harnesses refuse bulk merges in auto mode. Don't try to work around that. Give the user the exact command and ask them to run it themselves (in Claude Code: `! gh merge --yes ...`).
