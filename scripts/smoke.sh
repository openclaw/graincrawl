#!/usr/bin/env bash
set -euo pipefail

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME="$tmp/home" XDG_CONFIG_HOME="$tmp/config" XDG_CACHE_HOME="$tmp/cache" XDG_STATE_HOME="$tmp/state"
export GRAINCRAWL_NO_UPDATE_CHECK=1 GRAINCRAWL_GRANOLA_PROFILE="$tmp/Granola"
mkdir -p "$HOME" "$XDG_CONFIG_HOME" "$XDG_CACHE_HOME" "$XDG_STATE_HOME"

help=$(./bin/graincrawl --help 2>&1)
printf '%s\n' "$help"
grep -Fq 'graincrawl archives Granola' <<<"$help"
grep -Fq 'metadata' <<<"$help"
grep -Fq 'tui' <<<"$help"

graincrawl=(./bin/graincrawl --config "$tmp/config.toml" --json)
"${graincrawl[@]}" version | grep -F '"version"' >/dev/null
GRAINCRAWL_DB_PATH="$tmp/graincrawl.db" "${graincrawl[@]}" init | grep -F '"config_path"' >/dev/null
"${graincrawl[@]}" metadata | grep -F '"schema_version"' >/dev/null
"${graincrawl[@]}" status | grep -F '"databases"' >/dev/null
"${graincrawl[@]}" tui | grep '^\[' >/dev/null
"${graincrawl[@]}" snapshot create --out "$tmp/snapshot" | grep -F '"manifest"' >/dev/null
