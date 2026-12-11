#!/bin/sh
# What changed since origin/develop (committed, staged, unstaged and untracked), for
# `make test-changed` / `make lint-changed`. Usage: changed.sh <mode>
#   full      prints "full" if shared config changed (Makefile, CI, Dockerfile, go.mod/sum,
#             lint config, anything in frontend/ outside src/, scripts/), else nothing
#   check     only verifies the base ref exists (exit 2 if not)
#   gopkgs    Go packages to test as ./dir paths relative to backend/: the package of every
#             changed file under backend/ (a testdata, embedded or dist file maps to the
#             nearest directory above it with .go files; deleted files count)
#   gofiles   changed .go files relative to backend/
#   webfiles  changed, existing frontend files relative to frontend/ (src/ only)
#   internal  prints "yes" if any Go file under backend/internal changed
# BASE overrides the comparison ref (default origin/develop); exits 2 if it doesn't exist.
cd "$(dirname "$0")/.." || exit 2
base=${BASE:-origin/develop}
git rev-parse --verify -q "$base^{commit}" >/dev/null || {
	echo "changed.sh: $base not found; run git fetch origin develop" >&2
	exit 2
}
mb=$(git merge-base "$base" HEAD 2>/dev/null) || mb=$base

all() {
	{
		git diff --name-only "$mb"
		git ls-files --others --exclude-standard
	} | sort -u
}

case $1 in
check) ;;
full)
	all | /usr/bin/grep -qE '^(Makefile|Dockerfile|\.forgejo/|backend/go\.(mod|sum)$|backend/\.golangci\.yml$|scripts/|frontend/[^/]+$|frontend/(public|mock)/)' && echo full
	;;
gofiles) all | sed -n 's#^backend/\(.*\.go\)$#\1#p' ;;
gopkgs)
	all | sed -n 's#^backend/\(.*\)/[^/]*$#\1#p' | sort -u | while IFS= read -r d; do
		while [ -n "$d" ] && [ "$d" != . ]; do
			if [ -d "backend/$d" ] && ls "backend/$d"/*.go >/dev/null 2>&1; then
				echo "./$d"
				break
			fi
			case $d in */*) d=${d%/*} ;; *) d= ;; esac
		done
	done | sort -u
	;;
webfiles) all | sed -n 's#^frontend/\(src/.*\)$#\1#p' | while IFS= read -r f; do [ -f "frontend/$f" ] && echo "$f"; done ;;
internal) all | /usr/bin/grep -qE '^backend/internal/.*\.go$' && echo yes ;;
*)
	echo "usage: changed.sh full|gopkgs|gofiles|webfiles|internal" >&2
	exit 2
	;;
esac
exit 0
