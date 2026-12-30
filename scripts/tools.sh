# shellcheck shell=bash
# Shared by the other scripts, which source it. CI runs the same scripts, so the
# tool versions are defined only here. Renovate updates them.

GO_IMAGE=docker.io/library/golang:1.27.5
GOLANGCI_LINT_IMAGE=docker.io/golangci/golangci-lint:v2.16.0
HADOLINT_IMAGE=ghcr.io/hadolint/hadolint:v2.19.0
# Version 2 has no published image, so lint.sh builds it from the tag.
APP_LINTER_SOURCE=https://github.com/frenck/action-app-linter.git#v2.21.3:src

app_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/../shx-mqtt" && pwd)

# Usage: in_container [podman options] <image> [command]
# Runs in the app folder. SELinux blocks the bind mount without label=disable.
in_container() {
  podman run --rm --init --security-opt label=disable \
    -v "$app_dir:/src" -w /src "$@"
}
