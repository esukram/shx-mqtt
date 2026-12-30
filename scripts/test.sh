#!/usr/bin/env bash
# Runs the Go tests. Arguments replace the default package list, for example: -run TestName ./...
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/tools.sh"

if [ $# -eq 0 ]; then
  set -- ./...
fi
in_container "$GO_IMAGE" go test -race "$@"
