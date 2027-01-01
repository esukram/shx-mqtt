#!/usr/bin/env bash
# Checks the Go code (including its formatting), the Dockerfile, the app configuration
# and that the changelog describes the app version.
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/tools.sh"

echo "==> version and changelog"
"$(dirname "${BASH_SOURCE[0]}")/release-notes.sh" > /dev/null

echo "==> golangci-lint"
in_container "$GOLANGCI_LINT_IMAGE" golangci-lint run

echo "==> hadolint"
in_container "$HADOLINT_IMAGE" hadolint Dockerfile

echo "==> Home Assistant app linter"
in_container -e INPUT_PATH=/src -e INPUT_COMMUNITY=false "$APP_LINTER_IMAGE"
