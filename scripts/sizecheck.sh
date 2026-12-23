#!/usr/bin/env bash
# Report stripped binary size and linked modules; warn on growth vs a base ref.
# Usage: scripts/sizecheck.sh [base-ref]   (default: no comparison)
set -euo pipefail

threshold=${SIZE_WARN_PCT:-10}
cmds=(qm qm-ui)
tmp=$(mktemp -d)
cleanup() {
	git worktree remove --force "$tmp/base" 2>/dev/null || true
	rm -rf "$tmp"
}
trap cleanup EXIT

build() { # srcdir outdir
	local c
	for c in "${cmds[@]}"; do
		(cd "$1" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$2/$c" "./cmd/$c")
	done
}

mods() { go version -m "$1" | awk '$1=="dep"{print $2}' | sort; }

mkdir "$tmp/head"
build . "$tmp/head"

base=${1:-}
if [[ -n "$base" ]]; then
	git worktree add --detach "$tmp/base" "$base" >/dev/null
	mkdir "$tmp/basebin"
	build "$tmp/base" "$tmp/basebin"
fi

for c in "${cmds[@]}"; do
	new=$(wc -c <"$tmp/head/$c")
	mods "$tmp/head/$c" >"$tmp/$c.head"
	if [[ -z "$base" ]]; then
		echo "$c: $new bytes, $(wc -l <"$tmp/$c.head") linked modules"
		continue
	fi
	old=$(wc -c <"$tmp/basebin/$c")
	pct=$(((new - old) * 100 / old))
	echo "$c: $new bytes (base $old, ${pct}%)"
	if ((pct > threshold)); then
		echo "::warning::$c grew ${pct}% (threshold ${threshold}%)"
	fi
	mods "$tmp/basebin/$c" >"$tmp/$c.base"
	added=$(comm -13 "$tmp/$c.base" "$tmp/$c.head")
	if [[ -n "$added" ]]; then
		printf 'new modules linked into %s:\n%s\n' "$c" "$added"
	fi
done
