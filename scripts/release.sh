#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:-}
./scripts/check-version.sh "$version"
./scripts/publish.sh
gh workflow run release.yml --repo jdfwarrior/transcribr --ref main -f version="$version"
echo "Follow the build at https://github.com/jdfwarrior/transcribr/actions/workflows/release.yml"
