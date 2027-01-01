# shellcheck shell=bash
# Shared by the other scripts, which source it. CI runs the same scripts, so the
# tool versions are defined only here. Renovate updates them.

GO_IMAGE=docker.io/library/golang:1.27.5
GOLANGCI_LINT_IMAGE=docker.io/golangci/golangci-lint:v2.16.0
HADOLINT_IMAGE=ghcr.io/hadolint/hadolint:v2.20.0
APP_LINTER_IMAGE=ghcr.io/frenck/action-app-linter:3.0.0

app_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/../shx-mqtt" && pwd)

# Usage: in_container [podman options] <image> [command]
# Runs in the app folder. SELinux blocks the bind mount without label=disable.
in_container() {
  podman run --rm --init --security-opt label=disable \
    -v "$app_dir:/src" -w /src "$@"
}
