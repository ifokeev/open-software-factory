---
name: pr-hygiene
description: Keep diffs minimal, run documented tests and linters, and deliver draft PRs on factory/* branches.
---

# PR Hygiene

1. Read the target repository's `AGENTS.md` and any local `.agents/skills/` before editing code.
2. Make the smallest correct change at the root cause; avoid unrelated refactoring.
3. Run the repository's documented test suite, typechecks, and linter before finishing.
4. Always create a new branch prefixed with `factory/` and open a **draft** pull request. Never push to `main` or merge a PR.
5. Include exact verification commands and observed output in the PR body.
