#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
repo=jdfwarrior/transcribr
if [[ $(git branch --show-current) != main || -n $(git status --porcelain) ]] || ! git rev-parse --verify HEAD >/dev/null; then
    echo 'Commit your changes on main before publishing.' >&2
    exit 1
fi
gh auth status --hostname github.com
if ! git remote get-url origin >/dev/null 2>&1; then
    if gh repo view "$repo" --json name >/dev/null 2>&1; then
        git remote add origin "https://github.com/$repo.git"
    else
        gh repo create "$repo" --public --source=. --remote=origin \
            --description "Generate English video subtitles offline with Cohere Transcribe 2 Nano."
    fi
fi
case "$(git remote get-url --push --all origin)" in
    "https://github.com/$repo"|"https://github.com/$repo.git"|"git@github.com:$repo.git") ;;
    *) echo "Unexpected push destination. Expected github.com/$repo" >&2; exit 1 ;;
esac
git push --set-upstream origin main
gh repo view "$repo" --json url --jq .url
