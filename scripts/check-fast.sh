#!/usr/bin/env bash
# The quick loop while iterating (make check-fast). Against CHECK_FAST_BASE (HEAD by default) plus
# untracked files: go vet and go test -race for the changed Go packages and every package that
# imports them; oxfmt --check, oxlint and bun test for changed TypeScript. make check stays the gate.
#
#   --print   print the commands instead of running them
set -euo pipefail
export LC_ALL=C

print=0
while [ $# -gt 0 ]; do
  case "$1" in
    --print) print=1; shift ;;
    *) echo "check-fast: unknown argument $1" >&2; exit 2 ;;
  esac
done

cd "$(git rev-parse --show-toplevel)"
base="${CHECK_FAST_BASE:-HEAD}"

run() {
  if [ "$print" -eq 1 ]; then
    printf '%s\n' "$*"
  else
    echo "+ $*" >&2
    "$@"
  fi
}

changed=()
while IFS= read -r f; do
  [ -n "$f" ] && changed+=("$f")
done < <({ git diff --name-only "$base" --; git ls-files --others --exclude-standard; } | sort -u)
if [ "${#changed[@]}" -eq 0 ]; then
  echo "check-fast: nothing changed against $base" >&2
  exit 0
fi

go_dirs=()
ts_files=()
ts_dirs=()
for f in "${changed[@]}"; do
  case "$f" in
    testdata/*) go_dirs+=(".") ;;
    */testdata/*) go_dirs+=("${f%%/testdata/*}") ;;
    *.go | go.mod | go.sum) go_dirs+=("$(dirname "$f")") ;;
    node_modules/* | */node_modules/*) ;;
    *.ts | *.tsx | *.mts | *.cts | *.js | *.jsx | *.mjs | *.cjs)
      if [ -f "$f" ]; then
        ts_files+=("$f")
        ts_dirs+=("$(dirname "$f")")
      fi
      ;;
  esac
done

if [ -f go.mod ] && [ "${#go_dirs[@]}" -gt 0 ]; then
  roots=()
  while IFS= read -r d; do
    if [ "$d" = "." ] && printf '%s\n' "${changed[@]}" | grep -qxE 'go\.(mod|sum)'; then
      roots=(all)
      break
    fi
    if [ -d "$d" ] && pkg="$(go list "./$d" 2>/dev/null)"; then
      roots+=("$pkg")
    fi
  done < <(printf '%s\n' "${go_dirs[@]}" | sort -u)
  if [ "${#roots[@]}" -gt 0 ]; then
    if [ "${roots[0]}" = all ]; then
      pkgs=(./...)
    else
      pkgs=()
      while IFS= read -r p; do
        [ -n "$p" ] && pkgs+=("$p")
      done < <(
        go list -f '{{.ImportPath}} {{join .Deps " "}} {{join .TestImports " "}} {{join .XTestImports " "}}' ./... |
          awk -v roots="${roots[*]}" '
            BEGIN { n = split(roots, r, " "); for (i = 1; i <= n; i++) want[r[i]] = 1 }
            { for (i = 1; i <= NF; i++) if ($i in want) { print $1; next } }
          ' | sort -u
      )
    fi
    if [ "${#pkgs[@]}" -gt 0 ]; then
      run go vet "${pkgs[@]}"
      run go test -race "${pkgs[@]}"
    fi
  fi
fi

if [ -f package.json ] && [ "${#ts_files[@]}" -gt 0 ]; then
  run bunx --bun oxfmt --check --no-error-on-unmatched-pattern "${ts_files[@]}"
  run bunx --bun oxlint --no-error-on-unmatched-pattern "${ts_files[@]}"
  dirs=()
  while IFS= read -r d; do
    dirs+=("./$d")
  done < <(printf '%s\n' "${ts_dirs[@]}" | sort -u)
  if find "${dirs[@]}" -maxdepth 1 \( -name '*.test.ts' -o -name '*.test.tsx' \) -print -quit 2>/dev/null | grep -q .; then
    run bun test "${dirs[@]}"
  fi
fi
