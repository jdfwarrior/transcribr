#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
repo=jdfwarrior/transcribr
if [[ $(git branch --show-current) != main || -n $(git status --porcelain) ]] || ! git rev-parse --verify HEAD >/dev/null; then
    echo 'Commit your changes on main before publishing.' >&2
    exit 1
fi
if ! git remote get-url origin >/dev/null 2>&1; then
    git remote add origin "https://github.com/$repo.git"
fi
case "$(git remote get-url --push --all origin)" in
    "https://github.com/$repo"|"https://github.com/$repo.git"|"git@github.com:$repo.git") ;;
    *) echo "Unexpected push destination. Expected github.com/$repo" >&2; exit 1 ;;
esac
gh auth status --hostname github.com
# A configured remote can outlive a failed attempt to create the repository.
if ! gh repo view "$repo" --json name >/dev/null 2>&1; then
    gh repo create "$repo" --public \
        --description "Generate English video subtitles offline with Cohere Transcribe 2 Nano."
fi
git push --set-upstream origin main
gh repo view "$repo" --json url --jq .url
