#!/usr/bin/env bash
# One-shot release: bump version, verify, commit, push main, tag, then wait for
# the GitHub Actions build to attach its assets to the release.
#
# Usage: ./release.sh 0.7.3 ["optional note"]
set -euo pipefail

cd "$(dirname "$0")"

VERSION="${1:-}"
NOTE="${2:-}"
if [[ -z "$VERSION" ]]; then
  echo "usage: $0 <version> [note]" >&2
  exit 1
fi
VERSION="${VERSION#v}"
TAG="v${VERSION}"

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "missing required tool: $1" >&2; exit 1; }
}
need go
need git
need gh
need sed

branch="$(git rev-parse --abbrev-ref HEAD)"
if [[ "$branch" != "main" ]]; then
  echo "must be on main (current: $branch)" >&2
  exit 1
fi
if git rev-parse -q --verify "refs/tags/$TAG" >/dev/null; then
  echo "tag $TAG already exists" >&2
  exit 1
fi

# 1. bump the version in the two places that carry it
sed -i "s/var version = \"[^\"]*\"/var version = \"${VERSION}\"/" main.go
sed -i "s/VERSION=\"\${VERSION:-[^}]*}\"/VERSION=\"\${VERSION:-${VERSION}}\"/" build.sh
grep -q "var version = \"${VERSION}\"" main.go || { echo "version bump failed in main.go" >&2; exit 1; }
grep -q "VERSION=\"\${VERSION:-${VERSION}}\"" build.sh || { echo "version bump failed in build.sh" >&2; exit 1; }

# 2. verify before touching the remote
unformatted="$(gofmt -l .)"
if [[ -n "$unformatted" ]]; then
  echo "unformatted files (run gofmt -w):" >&2
  echo "$unformatted" >&2
  exit 1
fi
go vet ./...
go test -count=1 ./...
if command -v node >/dev/null 2>&1; then
  node --check web/app.js
fi

# 3. commit everything (this is the "commit" half of the script)
git add -A
if git diff --cached --quiet; then
  echo "nothing new to commit (version already ${VERSION})"
else
  git commit -m "release ${TAG}${NOTE:+: $NOTE}"
fi

# 4. push main (retry: pushes stall on some networks)
push_retry() {
  local ref="$1" i
  for i in 1 2 3; do
    if timeout 90 git push origin "$ref"; then return 0; fi
    echo "push $ref failed or timed out (attempt $i/3), retrying..." >&2
    sleep 3
  done
  return 1
}
push_retry main

# 5. tag; if the git push keeps failing, create the ref through the API
git tag -a "$TAG" -m "release ${TAG}"
if ! push_retry "$TAG"; then
  echo "tag push failed; creating $TAG on GitHub via API" >&2
  gh api repos/{owner}/{repo}/git/refs -f ref="refs/tags/$TAG" -f sha="$(git rev-parse HEAD)" >/dev/null
fi

# 6. make sure a release exists (the workflow creates one if missing)
if ! gh release view "$TAG" >/dev/null 2>&1; then
  if [[ -n "$NOTE" ]]; then
    gh release create "$TAG" --title "dstlauncher ${VERSION}" --notes "$NOTE"
  else
    gh release create "$TAG" --title "dstlauncher ${VERSION}" --generate-notes
  fi
fi

# 7. wait until the tag build attaches the five assets
echo "waiting for the ${TAG} build..."
for _ in $(seq 1 60); do
  n="$(gh release view "$TAG" --json assets --jq '.assets | length' 2>/dev/null || echo 0)"
  if [[ "$n" -ge 5 ]]; then
    echo "assets attached ($n)"
    break
  fi
  sleep 10
done

slug="$(gh repo view --json nameWithOwner -q .nameWithOwner)"
echo "released: https://github.com/${slug}/releases/tag/${TAG}"
