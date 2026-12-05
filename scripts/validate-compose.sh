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
if grep -Eq "(^|[[:space:]])-?[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+:5080:5080" "$compose_file"; then
  echo "santa-go must bind port 5080 to loopback, not all interfaces" >&2
  exit 1
fi
if ! grep -q '127.0.0.1:5080:5080' "$compose_file"; then
  echo "santa-go loopback port binding is required" >&2
  exit 1
fi
if grep -Eq '^[[:space:]]*SANTA_GO_SECURE_COOKIES:[[:space:]]*"?false"?' "$compose_file" && ! grep -q 'ASPNETCORE_ENVIRONMENT: Development' "$compose_file"; then
  echo "insecure cookies are allowed only in Development" >&2
  exit 1
fi
if grep -Eq ':[0-9]+:5432([[:space:]]|$)' "$compose_file"; then
  echo "database port must not be published" >&2
  exit 1
fi
if grep -Eq 'POSTGRES_PASSWORD=[^$}]' "$compose_file"; then
  echo "compose must not contain a literal database password" >&2
  exit 1
fi
printf 'compose validation passed\n'
