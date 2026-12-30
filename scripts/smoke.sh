#!/usr/bin/env bash
# Test the embedded engine and tools with the transcribe.cpp speech fixture.
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fixture=(build/transcribe.cpp-*/samples/jfk.wav)
movie="$tmp/A movie.2025.mp4"
srt="$tmp/A movie.2025.en.srt"
ffmpeg -v error -f lavfi -i color=size=160x90:rate=10 -i "${fixture[0]}" \
    -af 'pan=5.1|FC=c0' -shortest -c:v mpeg4 -c:a aac "$movie"
ffmpeg -v error -f lavfi -i color=size=160x90:rate=10 -f lavfi -i anullsrc=d=5 \
    -shortest -c:v mpeg4 -c:a aac "$tmp/silent.mp4"
printf 'country\n' > "$tmp/words.txt"
# Make sure Homebrew tools are unavailable to the standalone binary.
export PATH=/usr/bin:/bin
before=$(shasum "$movie")
dist/transcribr "$movie"
test -s "$srt"
test "$(grep -io country "$srt" | wc -l)" -eq 2
grep -Eq '^00:00:00,[0-9]{3} --> 00:00:02,[0-9]{3}$' "$srt"
dist/transcribr --overwrite --thorough --censor --words "$tmp/words.txt" "$movie"
test "$(grep -oF '****' "$srt" | wc -l)" -eq 2
grep -Fq '****.' "$srt"
if grep -qi country "$srt"; then exit 1; fi
test "$before" = "$(shasum "$movie")"
if dist/transcribr --thorough "$tmp/silent.mp4" 2>"$tmp/log"; then exit 1; fi
grep -q 'no speech recognized' "$tmp/log"
test ! -e "$tmp/silent.en.srt"
