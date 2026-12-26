# AGENTS.md

This file is for AI coding agents (Codex, opencode, Cursor, Claude Code and others). It covers two things: using gh merge, and working on this repo.

## Using gh merge to merge pull requests

gh merge merges every open pull request GitHub can merge. Merging can't be undone, so:

1. **Preview first:** `gh merge --dry-run --json` (add `-R owner/name`, `--all` or `--owner NAME` as needed).
2. Show the user which pull requests would merge and which would be skipped.
3. **Merge only after the user agrees:** run the same command with `--yes` in place of `--dry-run`.

For continuous mode, preview with `gh merge --all --auto --dry-run --json` or use the requested repo and filters. Get explicit agreement to include newly opened matching PRs before replacing `--dry-run` with `--yes`. A preview is always one read-only pass. Without `--auto`, the command makes one pass over up to 100 PRs per repo by default.

With `--auto`, the default is all matching PRs. An explicit `--limit` caps distinct matches per repo across the run. It refreshes after productive rounds and retries every 30 seconds when blocked. It stops when clear, only drafts remain or ten minutes pass without a merge. Only use `--rebase-dependabot` when requested. It posts one comment per conflicted Dependabot PR per run.

Several repos are merged at the same time, so progress lines from different repos can mix. PRs in one repo merge one at a time. A GitHub rate limit stops the run and leaves the rest as `skipped` with `not attempted: rate limited`. Wait before running it again.

Report each PR's final outcome once. `merged` means completed. `auto-merge` means pending on GitHub and can still complete after exit.

Without a terminal, gh merge never prompts. Without `--yes` it exits with 2 and changes nothing.

Exit codes:
- 0: done
- 1: error
- 2: not confirmed
- 3: some PRs are pending, skipped or failed (drafts excluded)

When you get 3, report pending, skipped and failed PRs with their `reason`.

If your harness refuses the merge, don't work around it. Give the user the exact command to run themselves.

The full guide is in [internal/skill/SKILL.md](internal/skill/SKILL.md). Install it as a skill with `gh merge install-skill`.

## Working on this repo

- Go 1.27+, a single binary, and `github.com/cli/go-gh/v2` as the only direct dependency.
- `main.go` holds the flags, prompt, exit codes and `install-skill`.
- `internal/merge` lists repos and PRs, classifies each PR, merges and reports.
- `internal/fakegh` is an in-memory GitHub GraphQL fake for tests.
- `internal/skill` holds the embedded SKILL.md and the installer.
- Checks: `gofmt -l .` must print nothing, `go vet ./...`, `go vet -tags demo ./...`, `go test -race ./...`.
- Tests never call GitHub. Don't merge real pull requests while testing; use `--dry-run`.
- When you change flags or output, update README.md, this file and internal/skill/SKILL.md together.
