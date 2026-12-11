#!/bin/sh
# What changed since origin/develop (committed, staged, unstaged and untracked), for
# `make test-changed` / `make lint-changed`. Usage: changed.sh <mode>
#   full      prints "full" if shared config changed (Makefile, CI, Dockerfile, go.mod/sum,
#             lint config, frontend lockfile/config, scripts/), else nothing
#   gopkgs    changed Go packages as ./dir paths relative to backend/ (existing dirs only)
#   gofiles   changed .go files relative to backend/
#   webfiles  changed frontend files relative to frontend/ (src/ only)
#   internal  prints "yes" if any Go file under backend/internal changed
# BASE overrides the comparison ref (default origin/develop).
cd "$(dirname "$0")/.." || exit 2
base=${BASE:-origin/develop}
mb=$(git merge-base "$base" HEAD 2>/dev/null) || mb=$base

all() {
	{
		git diff --name-only --diff-filter=d "$mb"
		git ls-files --others --exclude-standard
	} | sort -u
}

case $1 in
full)
	all | /usr/bin/grep -qE '^(Makefile|Dockerfile|\.forgejo/|backend/go\.(mod|sum)$|backend/\.golangci\.yml$|frontend/(package(-lock)?\.json|vite\.config\.ts|tsconfig\.json)$|scripts/)' && echo full
	;;
gofiles) all | sed -n 's#^backend/\(.*\.go\)$#\1#p' ;;
gopkgs) all | sed -n 's#^backend/\(.*\)/[^/]*\.go$#./\1#p' | sort -u ;;
webfiles) all | sed -n 's#^frontend/\(src/.*\)$#\1#p' ;;
internal) all | /usr/bin/grep -qE '^backend/internal/.*\.go$' && echo yes ;;
*)
	echo "usage: changed.sh full|gopkgs|gofiles|webfiles|internal" >&2
	exit 2
	;;
esac
exit 0
