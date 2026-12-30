# AGENTS.md

## Repository layout

- `shx-mqtt/` — Home Assistant app folder and container build context, including the Go module (`go.mod`, `cmd/shx-mqtt/`, `Dockerfile`, `config.yaml`, `translations/`, `.golangci.yaml`).
- `scripts/` — lint, format, and test scripts shared between local development and CI (`.github/workflows/ci.yaml`).
- `repository.yaml` — Home Assistant app repository metadata.

## Scripts

The scripts require only Podman. They run all tools in containers using pinned versions from `scripts/tools.sh`, and CI runs the same scripts so local and CI checks stay in sync.

```sh
scripts/format.sh             # format Go code in place (gofmt + goimports via golangci-lint fmt)
scripts/lint.sh               # run golangci-lint (incl. format check), hadolint, and HA app linter
scripts/test.sh               # run `go test -race ./...`
scripts/test.sh -run Foo ./...  # pass custom arguments to `go test -race`
podman build -t shx-mqtt shx-mqtt  # build the app image
```

Run `scripts/lint.sh` and `scripts/test.sh` before committing or opening a PR.

## Tool versions

- `scripts/tools.sh` is the single source of truth for tool versions. Do not duplicate tool versions in `.github/workflows/ci.yaml` or rely on host-installed Go/linters.
- `.github/renovate.json` has custom regex managers for `*_IMAGE=` and `APP_LINTER_SOURCE=` in `scripts/tools.sh`, so preserve their naming/format when editing `scripts/tools.sh`.
