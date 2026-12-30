#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:-}
number='(0|[1-9][0-9]*)'
if ! [[ "$version" =~ ^$number\.$number\.$number$ ]]; then
    echo 'Expected a version like 0.1.0, without a v prefix.' >&2
    exit 1
fi
if [[ -f Formula/transcribr.rb ]]; then
    ruby -rrubygems -e '
        current = File.read("Formula/transcribr.rb")[/version "([^"]+)"/, 1]
        abort "Cannot read the existing formula version" unless current
        abort "Choose a version newer than #{current}" unless Gem::Version.new(ARGV.first) > Gem::Version.new(current)
    ' "$version"
fi
