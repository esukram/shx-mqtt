#!/usr/bin/env bash
# Prints the CHANGELOG.md section of the version in config.yaml. Fails if the
# version is not a semantic version or has no section.
set -euo pipefail
app_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/../shx-mqtt" && pwd)

fail() {
  echo "error: $*" >&2
  exit 1
}

version=$(sed -nE 's/^version: "(.*)"$/\1/p' "$app_dir/config.yaml")
[[ $version =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$ ]] ||
  fail "config.yaml: version '$version' is not a semantic version"

# Home Assistant finds the notes of an update only below a heading that is
# exactly "## <version>", without brackets or a date.
notes=$(awk -v heading="## $version" '$0 == heading {f=1; next} /^## / {f=0} f' "$app_dir/CHANGELOG.md")
[[ $notes == *[![:space:]]* ]] ||
  fail "CHANGELOG.md has no notes below the heading '## $version'"

echo "$notes"
