#!/bin/sh
# Tests check-rules.sh in a scratch git repo: each fixture must trigger exactly its rule,
# the ignore marker must silence it, and a clean tree must pass.
set -u
src=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d) && trap 'rm -rf "$work"' EXIT
mkdir -p "$work/scripts" "$work/frontend/src/api" "$work/backend/internal/x" "$work/backend/cmd/nudge"
cp "$src/check-rules.sh" "$work/scripts/"
cd "$work" || exit 1
git init -q . && git config user.email t@t && git config user.name t

fails=0
expect() { # name want-substring
	out=$(sh scripts/check-rules.sh 2>&1) && code=0 || code=$?
	if [ -n "$2" ]; then
		case $out in *"$2"*) [ "$code" = 1 ] || { echo "FAIL $1: exit $code"; fails=1; } ;; *) echo "FAIL $1: want '$2', got: $out"; fails=1 ;; esac
	else
		[ "$code" = 0 ] || { echo "FAIL $1: want clean, got: $out"; fails=1; }
	fi
}
put() { printf '%s\n' "$2" >"$1"; git add "$1"; }

put backend/internal/x/x.go 'package x'
expect clean ""

put frontend/src/A.vue '<div v-html="x"></div>'
expect v-html "frontend/src/A.vue:1 vue-v-html"
put frontend/src/A.vue '<div v-html="x"></div> <!-- rule-ignore: vue-v-html sanitised -->'
expect v-html-ignored ""
put frontend/src/A.vue '<div style="color: red"></div>'
expect inline-style "vue-inline-style"
put frontend/src/A.vue '<div :class="a"></div>'
expect class-ok ""
put frontend/src/B.ts 'const ws = new WebSocket(u)'
expect websocket "web-http-outside-client"
git rm -q -f --cached frontend/src/B.ts && rm frontend/src/B.ts
put frontend/src/api/client.ts 'const ws = new WebSocket(u)'
expect client-ok ""
put backend/internal/x/x.go 'package x
func f() { panic("no") }'
expect panic "backend/internal/x/x.go:2 go-panic"
put backend/internal/x/x.go 'package x
// rule-ignore: go-panic -- cannot happen
func f() { panic("no") }'
expect panic-ignored ""
put backend/internal/x/x.go 'package x
func f() { fmt.Println("x") }'
expect print "go-print-logging"
put backend/cmd/nudge/main.go 'package main
func main() { fmt.Println("x") }'
put backend/internal/x/x.go 'package x'
expect cmd-print-ok ""
put backend/internal/x/x.go 'package x
var c = tls.Config{InsecureSkipVerify: true}'
expect tls "go-insecure-tls"
put backend/internal/x/x.go 'package x'

# exact rule names: go-panic-foo must not exempt go-panic
put backend/internal/x/x.go 'package x
// rule-ignore: go-panic-foo -- other rule
func f() { panic("no") }'
expect ignore-prefix "go-panic"
put backend/internal/x/x.go 'package x'

# untracked files are scanned (written without git add)
printf '%s\n' '<div v-html="x"></div>' >frontend/src/New.vue
expect untracked "frontend/src/New.vue:1 vue-v-html"
rm frontend/src/New.vue

# names with spaces and colons
printf '%s\n' '<div v-html="x"></div>' >"frontend/src/My File:1.vue"
expect odd-name "frontend/src/My File:1.vue:1 vue-v-html"
rm "frontend/src/My File:1.vue"
expect clean-again ""

[ "$fails" = 0 ] && echo "ok: check-rules tests"
exit "$fails"
