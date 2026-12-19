# Changelog fragments

Each pull request with a user-visible change adds a kebab-case Markdown file here, such as `faster-hub-snapshots.md`, instead of editing `CHANGELOG.md`. Releasing rewrites `CHANGELOG.md` from these fragments and deletes them.

```markdown
### Fixed

- Keep the glider open over Gale updrafts. (#12 by @alice)
```

- Use only the `###` headings `Added`, `Changed`, `Deprecated`, `Removed`, `Fixed` and `Security`, each followed by `- ` bullets.
- Write one sentence per bullet, at most 120 characters before the references, stating what a player or operator notices.
- End each bullet with its issue and pull request numbers and authors, such as `(#12 by @alice)`.
- Prefix breaking changes with `Breaking:`, and leave out refactors, tests, CI and docs.
