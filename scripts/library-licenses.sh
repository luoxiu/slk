#!/usr/bin/env bash
# Prints the license files of Go and of every library compiled into slk, on
# any platform we release for. scripts/agent-release.sh puts them in the
# packages. Fails if a library has none.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

printf '\n%s\n\nslk is built with Go and the libraries below. Their licenses:\n' "$(printf '=%.0s' {1..72})"

section() { # name, directory
	local files
	files=$(find -L "$2" -maxdepth 1 -type f \( -iname 'licen[sc]e*' -o -iname 'copying*' -o -iname 'notice*' \) | sort)
	if [ -z "$files" ]; then
		echo "library-licenses: no license file for $1 in $2" >&2
		exit 1
	fi
	while IFS= read -r f; do
		printf '\n%s\n%s: %s\n\n' "$(printf -- '-%.0s' {1..72})" "$1" "$(basename "$f")"
		cat "$f"
	done <<<"$files"
}

section "Go $(go env GOVERSION)" "$(go env GOROOT)"

modules=$(for t in darwin/arm64 darwin/amd64 linux/arm64 linux/amd64; do
	CGO_ENABLED=$([ "${t%/*}" = darwin ] && echo 1 || echo 0) GOOS=${t%/*} GOARCH=${t#*/} \
		go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/slk
done | sort -u)
while IFS=$'\t' read -r name dir; do
	section "$name" "$dir"
done <<<"$modules"
