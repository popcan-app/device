#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
script=$PWD/scripts/image-changed.sh
dockerfile=$PWD/Dockerfile
w=$(mktemp -d)
trap 'rm -rf "$w"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
git init -q "$w"
cd "$w"

commit() { git add -A && git commit -q --allow-empty -m "$1"; }
expect() {
  local got
  got=$(bash "$script" "$2")
  [ "$got" = "$1" ] || { echo "image-changed_test: $3: $got, not $1" >&2; exit 1; }
}
after() {
  git reset -q --hard "$base"
  mkdir -p "$(dirname "$2")"
  echo new >> "$2"
  commit "$2"
  expect "$1" "$base" "$2 changed"
}

mkdir docs
echo a > docs/A.md
echo code > main.go
commit base
base=$(git rev-parse HEAD)

expect false "$base" "nothing changed"
for f in docs/A.md docs/new.md README.md AGENTS.md CLAUDE.md CONTRIBUTING.md CLA.md; do after false "$f"; done
for f in docs/SOURCE.md docs/run.sh NOTICE LICENSE LICENSES/A.md main.go build/x/README.md it/a_test.go .github/workflows/release.yml versions/16.yaml; do after true "$f"; done

git reset -q --hard "$base"
echo b >> main.go
commit code
echo b >> docs/A.md
commit docs
expect true "$base" "code before the documents"
expect false "$(git rev-parse HEAD~1)" "documents after the published code"
ahead=$(git rev-parse HEAD)

git reset -q --hard "$base"
git mv main.go docs/main.md
commit moved
expect true "$base" "code moved into the documents"

git reset -q --hard "$base"
expect true "$ahead" "a published commit that isn't behind HEAD"
expect true "" "nothing published"
expect true --all "not a commit"
expect true 0123456789012345678901234567890123456789 "an unknown commit"

sed -n 's/^COPY \(.*\) [^ ]*$/\1/p' "$dockerfile" | grep -v -- --from= | tr ' ' '\n' | grep -v '^--' | sort -u > "$w/copied"
[ -s "$w/copied" ]
while IFS= read -r f; do after true "${f%/}$([ "${f%/}" = "$f" ] || echo /x)"; done < "$w/copied"
echo "image-changed_test: ok"
