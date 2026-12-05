#!/bin/sh
set -eu

if [ "${1:-}" = "--migrate" ]; then
  exec /usr/local/bin/santa-go "$@"
fi

/usr/local/bin/santa-go --migrate
exec /usr/local/bin/santa-go "$@"
