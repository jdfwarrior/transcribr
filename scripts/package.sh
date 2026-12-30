#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:-}
./scripts/check-version.sh "$version"
[[ $(uname -s) == Darwin && $(uname -m) == arm64 ]] || { echo "Build on Apple Silicon macOS" >&2; exit 1; }
[[ $(dist/transcribr --version) == "$version" ]] || { echo "Binary version mismatch" >&2; exit 1; }

# Verify the actual deployment target, including any cached native tools.
for tool in dist/transcribr bundle/{ffmpeg,ffprobe,recognize}; do
    minos=$(otool -l "$tool" | awk '/minos/ {print $2}')
    if [[ -z "$minos" ]] || ! awk -v target="$minos" 'BEGIN {exit !(target+0 <= 15.0)}'; then
        echo "Unexpected deployment target for $tool ($minos). Rebuild with a fresh build directory." >&2
        exit 1
    fi
    codesign --verify "$tool"
done

archive="transcribr-$version-darwin-arm64.tar.gz"
mkdir -p dist/Formula
(
    cd dist
    COPYFILE_DISABLE=1 tar -cf - transcribr | gzip -1 > "$archive"
    shasum -a 256 "$archive" > SHA256SUMS
)
hash=$(awk '{print $1}' dist/SHA256SUMS)
sed -e "s/@VERSION@/$version/g" -e "s/@SHA256@/$hash/g" \
    packaging/transcribr.rb.in > dist/Formula/transcribr.rb
ruby -c dist/Formula/transcribr.rb
echo "Packaged dist/$archive"
