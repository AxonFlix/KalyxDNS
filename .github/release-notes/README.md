# Release Notes Authoring

Release notes are assembled by `.github/workflows/release.yml` from two files:

1. `summary-template.md` — the fixed top summary block (logo, title, links, badges,
download link, current setup metadata and short introduction). Placeholders are
filled from the actual build.
2. `<tag>.md` — the changes for that release only. Example: for tag `v1.0.0`, create
`v1.0.0.md` before pushing the tag.

The release workflow never uses the root `README.md` as release notes. If the
version-specific file is missing or its headings are wrong, the workflow stops before
creating a release.

## Required format

```markdown
### Neler Yeni (TR)

#### Eklenen

- ...

#### Düzeltilen

- ...

### What's New (EN)

#### Added

- ...

#### Fixed

- ...
```

Rules:

* Both section headings must exist, in the order above: `### Neler Yeni (TR)` and
`### What's New (EN)`.
* Do not add a level-1 or level-2 heading to the version file. Use level-4 headings for
the `Eklenen`/`Düzeltilen` and `Added`/`Fixed` subsections.
* Leave a blank line between a heading and the following list, and between the HTML
summary block and the Markdown notes.
* Write every change as a Markdown list item starting with `- `.
* Include additions and fixes for this release only; do not copy the README.
* Release tags use `vMAJOR.MINOR.PATCH` (for example `v1.0.0`).
* The file name is the exact tag plus `.md`.

## Publishing

```powershell
git tag v1.0.0
git push origin v1.0.0
```

The workflow validates the tag, tests and builds the project, creates the NSIS setup
and portable executable, publishes the GitHub Release and updates the release fields
(including JSON-LD) in `web/index.html` and `web/en/index.html` on `main`.
