---
name: conventional-commits
description: Format all git commit messages and draft PR titles according to the Conventional Commits v1.0.0 specification.
---

# Conventional Commits v1.0.0

Follow the [Conventional Commits v1.0.0](https://www.conventionalcommits.org/en/v1.0.0/) specification for every commit message and draft pull request title.

## Structure

```text
<type>[optional scope][optional !]: <description>

[optional body]

[optional footer(s)]
```

## Core Rules

1. **Header format:** Start with a lowercase `<type>`, optional `(scope)`, optional `!` for breaking changes, a colon + single space (`: `), and a concise imperative `<description>` without a trailing period.
2. **Primary types & SemVer:**
   - `feat`: introduces a new feature (`MINOR` in SemVer).
   - `fix`: patches a bug (`PATCH` in SemVer).
   - Other common types: `build`, `chore`, `ci`, `docs`, `perf`, `refactor`, `revert`, `style`, `test`.
3. **Scope:** Optional lowercase noun in parentheses naming the affected component or package, e.g. `feat(api):`, `fix(auth):`, `docs(triggers):`.
4. **Breaking changes (`MAJOR` in SemVer):** Indicate breaking changes either with `!` immediately before `:` (e.g. `feat(config)!:`) and/or a `BREAKING CHANGE: <description>` footer (uppercase `BREAKING CHANGE` or `BREAKING-CHANGE` followed by `: `).
5. **Body:** Optional free-form explanation separated from the description by one blank line. Use it to explain *why* the change is needed when the header alone is not enough.
6. **Footers:** Separated from the body (or header) by one blank line using Git trailer format (`Token: value` or `Token #value`, with `-` instead of spaces in multi-word tokens except `BREAKING CHANGE`), e.g. `Refs: #123`, `Fixes #42`, `Reviewed-by: ...`.

## Agent Workflow Guidelines

- Check the target repository's `AGENTS.md`, `.agents/skills/`, or commitlint config first for any repo-specific allowed types or scopes.
- Keep commits atomic—one logical type and unit of change per commit.
- Never embed secrets, credentials, or internal planning references in commit messages or PR titles.

## Examples

```text
feat(webhook): add HMAC-SHA256 verification for Cloudflare triggers
```

```text
fix(broker): strip base64-encoded vault tokens from stdout logs

Fixes #42
```

```text
feat(spec)!: move trigger definitions to triggers/ directory

BREAKING CHANGE: top-level `webhooks/` files must migrate to `triggers/*.yaml`.
```

```text
docs(security): clarify Cloudflare isolation in secrets-boundaries diagram
```
