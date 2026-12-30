#!/bin/sh
set -eu
cd "$(dirname "$0")"

if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
    echo 'Usage: ./release.sh v1.2.3 [commit-message]' >&2
    exit 1
fi

tag=$1
if ! git check-ref-format "refs/tags/$tag" || ! printf '%s\n' "$tag" | grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'; then
    echo 'Expected a stable version like v1.2.3' >&2
    exit 1
fi
if [ "$(git branch --show-current)" != main ]; then
    echo 'Switch to main before releasing.' >&2
    exit 1
fi
if git show-ref --verify --quiet "refs/tags/$tag"; then
    echo "Tag $tag already exists." >&2
    exit 1
fi

git add -A
if ! git diff --cached --quiet; then
    git commit -m "${2:-Release $tag}"
fi
git tag "$tag"
if ! git push --atomic origin main "refs/tags/$tag"; then
    echo "To retry the push, run git push --atomic origin main refs/tags/$tag" >&2
    exit 1
fi
