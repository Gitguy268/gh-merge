# Changelog

All notable changes to gh-merge are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## [0.3.0] - 2026-12-26

- `--all` and `--owner` now handle up to 8 repositories at once, both when listing and when merging. Pull requests inside one repository still merge one at a time, with the same re-check after each merge.
- The list of repositories is read from both ends at once.
- Progress lines appear in the order merges finish. The preview and the JSON keep their order.
- A GitHub rate limit, including the secondary one, now stops a single pass too. PRs that were not started are reported as `skipped` with `not attempted: rate limited`.
- Ctrl+C with `--auto` waits for merges that were already sent, so the report shows their real outcome.

## [0.2.0] - 2026-12-12

- `gh merge --all --auto --yes` now retries the backlog and includes newly opened matching PRs. Refreshes immediately after progress and every 30 seconds when blocked. Stops when clear, only drafts remain or ten minutes pass without a merge.
- One confirmation covers new matches. Continuous mode scans all pages by default and respects a per-repository limit across retries. Dry runs remain read-only and single-pass.
- Rechecks eligibility, guards merges with the expected head SHA, monitors GitHub's queue and requests each Dependabot rebase at most once when enabled.
- Shows remaining PRs, reasons and retry timing. JSON counts each PR once. Pending GitHub auto-merges now return exit code 3 and may complete after exit.

## [0.1.0] - 2026-11-24

First release.

- `gh merge` merges every open pull request GitHub can merge in the current repo, one repo (`-R`), every repo you own (`--all`) or every repo of a user or org (`--owner`). Archived repos are skipped, and so are forks unless you pass `--include-forks`.
- Skips drafts and pull requests with conflicts, and ignores CI status. Asks GitHub again when mergeability hasn't been computed yet, and re-checks each pull request after a merge in the same repo.
- Filters: `--author`, `--label`, `--base`, `--limit`.
- Merge options: `--method` (the default is what the repo allows), `--auto` for auto-merge when a merge is refused, `--delete-branch`, `--rebase-dependabot`.
- Safe for AI coding agents and scripts: never prompts without a terminal, `--dry-run`, `--yes`, `--json`, documented exit codes.
- `gh merge install-skill` installs a SKILL.md for Claude Code, Codex, opencode and `~/.agents`, and `AGENTS.md` covers tools that read that file.

[0.3.0]: https://github.com/Gitguy268/gh-merge/releases/tag/v0.3.0
[0.2.0]: https://github.com/Gitguy268/gh-merge/releases/tag/v0.2.0
[0.1.0]: https://github.com/Gitguy268/gh-merge/releases/tag/v0.1.0
