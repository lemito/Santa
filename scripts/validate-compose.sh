#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
compose_file="compose.yaml"
database_url=$(awk '
  /^[[:space:]]+DATABASE_URL:/ {
    sub(/^[[:space:]]+DATABASE_URL:[[:space:]]*/, "")
    print
    exit
  }
' "$compose_file")
if [[ "$database_url" != 'postgres://santa:${POSTGRES_PASSWORD}@db:5432/santa' ]]; then
  echo "DATABASE_URL must use the POSTGRES_PASSWORD interpolation" >&2
  exit 1
fi
if ! awk '
  /^  santa-go:/ { in_go=1; next }
  /^  [A-Za-z0-9-]+:/ { in_go=0 }
  in_go && /healthcheck:/ { found=1 }
  END { exit(found ? 0 : 1) }
' "$compose_file"; then
  echo "santa-go service is missing healthcheck" >&2
  exit 1
fi
printf 'compose validation passed\n'
