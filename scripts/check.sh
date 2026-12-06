#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
native_prefix="$PWD/build-native-prefix"
go_cmd="${GO:-$(command -v go)}"
if [[ "$go_cmd" == /snap/bin/go && -x /snap/go/current/bin/go ]]; then go_cmd=/snap/go/current/bin/go; fi
cmake -S . -B build -DCMAKE_BUILD_TYPE=Release
cmake --build build -j 2
ctest --test-dir build --output-on-failure
cmake --install build --prefix "$native_prefix"
mkdir -p artifacts/coverage
if [[ -z "${SANTA_GO_TEST_DB:-${SANTA_TEST_DB:-}}" ]]; then
  echo "Set SANTA_TEST_DB or SANTA_GO_TEST_DB to a disposable PostgreSQL database" >&2
  exit 1
fi
SANTA_GO_TEST_DB="${SANTA_GO_TEST_DB:-${SANTA_TEST_DB:-}}"
(cd go && DATABASE_URL="$SANTA_GO_TEST_DB" ASPNETCORE_ENVIRONMENT=Development SANTA_GO_SECURE_COOKIES=false SANTA_GO_PUBLIC_ORIGIN=http://127.0.0.1:5080 PKG_CONFIG_PATH="$native_prefix/lib/pkgconfig" LD_LIBRARY_PATH="$native_prefix/lib" "$go_cmd" run ./cmd/santa-go --migrate)
(cd go && env -u SANTA_TEST_DB PKG_CONFIG_PATH="$native_prefix/lib/pkgconfig" LD_LIBRARY_PATH="$native_prefix/lib" "$go_cmd" test ./...)
(cd go && env -u SANTA_TEST_DB PKG_CONFIG_PATH="$native_prefix/lib/pkgconfig" LD_LIBRARY_PATH="$native_prefix/lib" "$go_cmd" test -race ./...)
(cd go && SANTA_TEST_DB="$SANTA_GO_TEST_DB" PKG_CONFIG_PATH="$native_prefix/lib/pkgconfig" LD_LIBRARY_PATH="$native_prefix/lib" "$go_cmd" test ./internal/store -run '^TestPostgresConstraintsAndLifecycle$' -count=1)
(cd go && SANTA_TEST_DB="$SANTA_GO_TEST_DB" PKG_CONFIG_PATH="$native_prefix/lib/pkgconfig" LD_LIBRARY_PATH="$native_prefix/lib" "$go_cmd" test ./internal/migrations -run '^TestRunIsRepeatableAndDetectsChecksumDrift$' -count=1)