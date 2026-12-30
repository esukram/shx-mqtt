#!/usr/bin/env bash
# Formats the Go code in place. lint.sh reports code that is not formatted.
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/tools.sh"

in_container "$GOLANGCI_LINT_IMAGE" golangci-lint fmt
