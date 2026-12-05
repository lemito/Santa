#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ $# -ne 1 || -z "$1" ]]; then
  echo "usage: $0 IMAGE" >&2
  exit 2
fi
if ! command -v docker >/dev/null 2>&1; then
  echo "docker is required for image validation" >&2
  exit 2
fi

submodule_status=$(git submodule status -- third_party/yasl)
if [[ -z "$submodule_status" || "$submodule_status" == -* || "$submodule_status" == +* ]]; then
  echo "third_party/yasl must be an initialized, clean Git submodule" >&2
  exit 1
fi

image=$1
docker build -f go/Dockerfile -t "$image" .
docker run --rm --entrypoint /bin/sh "$image" -ceu '
  test -x /usr/local/bin/santa-go
  test -f /usr/local/lib/libsanta_native.so.1.0.0
  test -L /usr/local/lib/libsanta_native.so.1
  test -n "$LD_LIBRARY_PATH"
'
printf 'Go image validation: PASS\n'
