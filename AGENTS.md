# AGENTS.md

## Repository layout

- `shx-mqtt/` — Home Assistant app folder and container build context, including the Go module (`go.mod`, `cmd/shx-mqtt/`, `Dockerfile`, `config.yaml`, `translations/`, `.golangci.yaml`).
- `docs/` — developer documentation, starting at `docs/index.md`.
- `scripts/` — lint, format, and test scripts shared between local development and CI (`.github/workflows/ci.yaml`).
- `DEVELOPMENT.md` — contributor guide covering setup, tests, and the release process.
- `repository.yaml` — Home Assistant app repository metadata.
- `t3.json` — T3 Code project file; it sets the project icon.

## Scripts

The scripts require only Podman. They run all tools in containers using pinned versions from `scripts/tools.sh`, and CI runs the same scripts so local and CI checks stay in sync.

```sh
scripts/format.sh             # format Go code in place (gofmt + goimports via golangci-lint fmt)
scripts/lint.sh               # check version/changelog, run golangci-lint (incl. format check), hadolint, and HA app linter
scripts/test.sh               # run `go test -race ./...`
scripts/test.sh -run Foo ./...  # pass custom arguments to `go test -race`
scripts/release-notes.sh      # print the changelog section of the version in config.yaml
podman build -t shx-mqtt shx-mqtt  # build the app image
```

Run `scripts/lint.sh` and `scripts/test.sh` before committing or opening a PR.

## Versioning and changelog

- The app follows Semantic Versioning. `version` in `shx-mqtt/config.yaml` is the single source of truth. Change it only in a release PR (`chore(release): <version>`), because Home Assistant offers the update as soon as the change is on `main`. The steps are in `DEVELOPMENT.md`, section "Release".
- The public interface is what users depend on: the app options, the MQTT topics and the Home Assistant entities. Breaking changes to it need a new major version, or a new minor version before 1.0.0.
- Every PR with a notable change adds an entry to `## Unreleased` in `shx-mqtt/CHANGELOG.md`, below a Keep a Changelog heading (`### Added`, `### Changed`, `### Fixed`, ...). Write it for users of the app. Mark breaking changes with "(breaking)".
- Version headings must be exactly `## <version>`, without brackets or a date. Home Assistant does not find the notes of an update otherwise. The release date goes in the first line below the heading.

## Tool versions

- `scripts/tools.sh` is the single source of truth for tool versions. Do not duplicate tool versions in `.github/workflows/ci.yaml` or rely on host-installed Go/linters.
- `.github/renovate.json` has a custom regex manager for `*_IMAGE=` in `scripts/tools.sh`, so preserve that naming/format.

## Documentation

- `docs/` is for developers and agents. Start at `docs/index.md` and open only the topic files the task needs.
- Keep one file per domain and each fact in exactly one file; link from other files instead of repeating it. List the topic files only in `docs/index.md`, not here. The only exceptions are the controller safety warning (and its link to `docs/safety.md`), which is repeated in `docs/index.md` and below, and the privacy rule below (and its link to `docs/records.md`), so everybody sees them.
- Add a row to the table in `docs/index.md` (what is in it and when to read it) whenever you add a topic file. Keep `docs/index.md` free of other details.
- Update the matching topic file in the same PR when changing serial settings, telegrams, records, or read behavior.
- Keep user documentation in `shx-mqtt/DOCS.md`, because Home Assistant shows it in the app.
- This repository is public. Never add data of a real installation, such as names of sensors or devices, screen texts, codes or addresses. See "Data of a real installation" in `docs/records.md`.

## Controller safety

- Never send a new telegram to a real controller without the owner's approval; some reads corrupt controller RAM. See `docs/safety.md`.
