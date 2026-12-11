#!/bin/sh
# Deterministic review rules: the mechanical findings the reviewer used to make, as greps.
# Each failure prints `file:line rule: message`; exit 1 if there are any. Plain sh + grep,
# runs from anywhere in the repo, no Docker. A line (or the line above it) containing
# `rule-ignore: <rule>` is exempt, with a reason after it.
# Add a rule: one `rule` call below (name, message, grep -E pattern, files).
cd "$(dirname "$0")/.." || exit 2

fails=0
tmp=$(mktemp) || exit 2
trap 'rm -f "$tmp"' EXIT

# rule NAME MESSAGE PATTERN FILES  (FILES: newline separated paths, so names with spaces or
# colons work; they come from git, so build output is never scanned)
rule() {
	name=$1 msg=$2 pat=$3 list=$4
	[ -n "$list" ] || return 0
	printf '%s\n' "$list" | while IFS= read -r file; do
		[ -f "$file" ] || continue
		/usr/bin/grep -nE -- "$pat" "$file" 2>/dev/null | while IFS= read -r hit; do
			line=${hit%%:*}
			text=${hit#*:}
			# exact rule name: `rule-ignore: go-panic` must not exempt `go-panic-foo`
			ign="rule-ignore: $name([^A-Za-z0-9_-]|$)"
			printf '%s\n' "$text" | /usr/bin/grep -qE -- "$ign" && continue
			if [ "$line" -gt 1 ] && sed -n "$((line - 1))p" "$file" | /usr/bin/grep -qE -- "$ign"; then
				continue
			fi
			echo "$file:$line $name: $msg"
		done
	done >>"$tmp"
}

# files REGEX-INCLUDE REGEX-EXCLUDE: tracked and untracked (not ignored) files matching the
# first and not the second. Reads the index only; never changes it.
files() {
	{ git ls-files; git ls-files --others --exclude-standard; } | sort -u |
		/usr/bin/grep -E -- "$1" | /usr/bin/grep -vE -- "$2"
}

vue=$(files '^frontend/src/.*\.vue$' '^$')
web=$(files '^frontend/src/.*\.(vue|ts)$' '(\.test\.ts$|^frontend/src/api/client\.ts$)')
# Server code: Go outside tests, test helpers and the entrypoints (cmd/, internal/cli print).
gosrv=$(files '^backend/.*\.go$' '(_test\.go$|^backend/cmd/|^backend/internal/cli/|test/[^/]*\.go$)')
goall=$(files '^backend/.*\.go$' '_test\.go$')
secrets="$goall
$vue"

{
	rule vue-v-html "v-html renders server data as HTML (XSS); use text interpolation" 'v-html' "$vue"
	rule vue-inline-style "inline styles are forbidden (CSP); use a scoped class" '(^|[[:space:]])(:style|style)=' "$vue"
	rule web-http-outside-client "HTTP and WebSockets go through src/api/client.ts" \
		'(window|globalThis)\.fetch|XMLHttpRequest|axios|new WebSocket|EventSource\(' "$web"
	rule go-print-logging "use log/slog, not print statements" \
		'(^|[^.[:alnum:]_])(print|println)\(|fmt\.Print|log\.(Print|Fatal|Panic)' "$gosrv"
	rule go-panic "no panics outside main; return an error" '(^|[^.[:alnum:]_])panic\(' "$gosrv"
	rule go-insecure-tls "TLS verification must not be skipped" 'InsecureSkipVerify:[[:space:]]*true' "$goall"
	rule secret-in-code "private key material in the repo" '-----BEGIN [A-Z ]*PRIVATE KEY-----' "$secrets"
}

if [ -s "$tmp" ]; then
	sort -u "$tmp"
	echo "FAIL: check-rules ($(sort -u "$tmp" | wc -l | tr -d ' ') violations)"
	exit 1
fi
echo "ok: check-rules"
