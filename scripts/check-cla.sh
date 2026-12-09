#!/usr/bin/env bash
# Fails when the author of a pull request has not accepted CLA.md by adding cla/<login>.md.
# Runs on the merge commit of the pull request (fetch-depth: 2) with PR_AUTHOR and PR_ASSOCIATION
# from the event. Both are untrusted, and so is everything under cla/: none of it is executed.
set -euo pipefail
export LC_ALL=C
version=1
author="${PR_AUTHOR:-}"
association="${PR_ASSOCIATION:-}"

fail() {
  echo "check-cla: $*" >&2
  exit 1
}

if [ "$author" = "dependabot[bot]" ]; then
  echo "check-cla: Dependabot needs no agreement"
  exit 0
fi
[[ $author =~ ^[A-Za-z0-9][A-Za-z0-9_-]{0,38}$ ]] || fail "PR_AUTHOR is not the login of a person's GitHub account"
case "$association" in
  OWNER | MEMBER)
    echo "check-cla: $author belongs to the organization"
    exit 0
    ;;
esac

cd "$(dirname "$0")/.."
git rev-parse --verify --quiet 'HEAD^2^{commit}' >/dev/null ||
  fail "HEAD is not the merge commit of a pull request; check it out with fetch-depth: 2"

login="$(printf '%s' "$author" | tr '[:upper:]' '[:lower:]')"
file="cla/$login.md"
text="I have read and agree to the Popcan Contributor License Agreement, version $version (CLA.md).

GitHub account: $login"

changed="$(mktemp)"
trap 'rm -f "$changed"' EXIT
git diff --no-ext-diff --no-renames --name-only -z 'HEAD^1' HEAD -- ':(top,icase)cla' ':(top,icase)cla/**' >"$changed"
while IFS= read -r -d '' path; do
  [ "$path" = "$file" ] ||
    fail "the pull request changes a file under cla/ other than $file; add only your own, named in lower case"
done <"$changed"

entry="$(git ls-tree HEAD -- "$file")"
full="$(printf '%s\n' "$text" | git hash-object --stdin)"
bare="$(printf '%s' "$text" | git hash-object --stdin)"
case "$entry" in
  "100644 blob $full"$'\t'"$file" | "100644 blob $bare"$'\t'"$file")
    echo "check-cla: $author accepted version $version"
    exit 0
    ;;
esac

if [ -z "$entry" ]; then
  reason="$author has not accepted the contributor agreement: $file is missing"
else
  reason="$file is not a plain file with the text of version $version"
fi
cat >&2 <<EOF
check-cla: $reason

Read CLA.md and CONTRIBUTING.md. If you agree, add $file to this pull request with exactly this text:

$text
EOF
exit 1
