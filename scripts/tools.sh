# shellcheck shell=bash
# Shared by the other scripts, which source it. CI runs the same scripts, so the
# tool versions are defined only here. Renovate updates the tags and digests, but
# does not add a digest to a new image.

GO_IMAGE=docker.io/library/golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a
GOLANGCI_LINT_IMAGE=docker.io/golangci/golangci-lint:v2.16.0@sha256:8e228091f8898f4c47250baee41ec2a45efe3a4e8d34872a3d041b05ce86ff93
HADOLINT_IMAGE=ghcr.io/hadolint/hadolint:v2.20.0@sha256:7e7f666cce0dbb21a0e4b0fea3de46ad2bb721202c45ec6653412292fce94d42
APP_LINTER_IMAGE=ghcr.io/frenck/action-app-linter:3.0.0@sha256:f82c24f37cd38973672f585b177952e303a707feadedba5c06d744881e6247a8

app_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/../shx-mqtt" && pwd)

# Usage: in_container [podman options] <image> [command]
# Runs in the app folder. SELinux blocks the bind mount without label=disable.
in_container() {
  podman run --rm --init --security-opt label=disable \
    -v "$app_dir:/src" -w /src "$@"
}
