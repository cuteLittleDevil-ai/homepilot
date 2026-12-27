#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
set -C
mkdir -p .secrets

for file in postgres_password neo4j_auth; do
    if [ "$file" = neo4j_auth ] && [ "${HOMEPILOT_GRAPH:-docker}" = desktop ]; then
        continue
    fi
    path=".secrets/$file"
    if [ -e "$path" ]; then
        if [ ! -f "$path" ] || [ ! -s "$path" ]; then
            echo "Invalid secret file: $path" >&2
            exit 1
        fi
        continue
    fi
    prefix=''
    if [ "$file" = neo4j_auth ]; then
        prefix='neo4j/'
    fi
    password=$(openssl rand -hex 24)
    printf '%s%s\n' "$prefix" "$password" > "$path"
done
