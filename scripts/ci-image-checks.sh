#!/usr/bin/env bash
# Requires a disposable PostgreSQL database and a local Chrome CDP endpoint.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${DATABASE_URL:?Set DATABASE_URL to a disposable database}"
: "${SANTA_CI_IMAGE:?Set SANTA_CI_IMAGE to the release image}"
: "${SANTA_PG_CONTAINER:?Set the disposable PostgreSQL container ID}"
: "${SANTA_PG_USER:?Set the PostgreSQL user}"
: "${SANTA_PG_DATABASE:?Set the disposable database name}"
port="${SANTA_CI_PORT:-5080}"
export SANTA_TEST_URL="http://127.0.0.1:$port"
export SANTA_SCREENSHOT_DIR="${SANTA_SCREENSHOT_DIR:-$PWD/artifacts/browser}"
mkdir -p artifacts "$SANTA_SCREENSHOT_DIR"
app="santa-ci-app-${RANDOM}-${RANDOM}"
security="${app}-security"
cleanup() {
  docker logs "$app" > artifacts/image.log 2>&1 || true
  docker logs "$security" > artifacts/security-image.log 2>&1 || true
  docker rm -f "$app" "$security" >/dev/null 2>&1 || true
}
trap cleanup EXIT
wait_ready() {
  local url="$1"
  for ((attempt=0; attempt<60; attempt++)); do
    if curl --fail --silent "$url/health/ready" >/dev/null; then return; fi
    sleep 1
  done
  echo 'Image did not become ready' >&2
  return 1
}
# Exercise the UID, filesystem policy, and resource limits from the chart.
docker run -d --name "$app" --network host --user 65534:65534 \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=16m --cap-drop ALL \
  --security-opt no-new-privileges --memory 192m --cpus 0.15 --pids-limit 128 \
  --no-healthcheck -e ASPNETCORE_ENVIRONMENT=Testing -e DATABASE_URL \
  -e SANTA_GO_RATE_LIMIT=10000 -e "SANTA_GO_ADDR=127.0.0.1:$port" "$SANTA_CI_IMAGE"
wait_ready "$SANTA_TEST_URL"
SANTA_GRAPH_LOAD=1 python3 scripts/http-smoke.py
SANTA_LOAD_REQUESTS=1000 SANTA_LOAD_WORKERS=40 python3 scripts/load-smoke.py
SANTA_GIFT_GRAPH_ONLY=1 SANTA_GIFT_GRAPH_EXTENDED=0 node scripts/browser-smoke.mjs
SANTA_GIFT_GRAPH_ONLY=1 SANTA_GIFT_GRAPH_EXTENDED=1 \
  SANTA_SCREENSHOT_DIR="$SANTA_SCREENSHOT_DIR/extended" node scripts/browser-smoke.mjs
SANTA_GIFT_GRAPH_EXTENDED=0 node scripts/verify-browser-smoke.mjs
# Pause writes before comparing exact database content across backup and restore.
docker stop "$app" >/dev/null
python3 scripts/ci-backup-check.py
# Keep rate-limiter state separate from the high-volume browser scenarios.
docker run -d --name "$security" --network host --user 65534:65534 \
  --read-only --cap-drop ALL --security-opt no-new-privileges --memory 192m \
  --no-healthcheck -e ASPNETCORE_ENVIRONMENT=Testing -e DATABASE_URL \
  -e "SANTA_GO_ADDR=127.0.0.1:$port" -e "SANTA_GO_PUBLIC_ORIGIN=$SANTA_TEST_URL" "$SANTA_CI_IMAGE"
wait_ready "$SANTA_TEST_URL"
SANTA_SECURITY_RATE_LIMIT=20 python3 scripts/security-smoke.py
