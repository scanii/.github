# Changelog check

The scanii repositories are released from their changelogs, so a pull request that would leave a
changelog unreleasable fails the `changelog` check instead of holding up the next release.

## The format

```markdown
# Changelog

## [Unreleased]

### Added

- `files process` accepts several paths (#132).

## [1.15.1] — 2026-12-23
```

- `## [Unreleased]` comes first, and stays there when it is empty. Then one `## [X.Y.Z]` entry per
  release, newest first, with an optional ` — date or title` after the version.
- Under `[Unreleased]`, every line is an item (`- `, continued on indented lines) in one of
  `### Added`, `### Changed`, `### Deprecated`, `### Removed`, `### Fixed` or `### Security`.

## What a pull request needs

- **A line of its own under `[Unreleased]`** if it changes anything users get, ending in the pull
  request's number: `(#132)`, not the number of the issue it fixes. This includes dependency
  updates and README changes. CI, tests and repository tooling need none.
- **The right section.** Added or Deprecated makes the next release a minor, Removed a major, and
  anything else a patch. A `feat:` title needs an Added or Deprecated line, and any other
  conventional title (`fix:`, `chore:`) cannot have an Added one.
- **No edits to released entries.**

If a pull request changes nothing for users, or corrects a released entry on purpose, label it
`no-changelog`. After changing a label or the title, re-run the check: it reads both again.

## Changing the check

`parse.go` and the path list in `check.go` follow the release automation, which reads the same
changelogs. Change both together. A change here applies to every repository once it is on `main`.
