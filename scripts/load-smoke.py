#!/usr/bin/env python3
"""Small repeatable HTTP load smoke for a running Go service."""
import concurrent.futures
import os
import time
import urllib.error
import urllib.request

BASE = os.environ.get("SANTA_TEST_URL", "http://127.0.0.1:5080").rstrip("/")
REQUESTS = int(os.environ.get("SANTA_LOAD_REQUESTS", "200"))
WORKERS = int(os.environ.get("SANTA_LOAD_WORKERS", "20"))


def request(path):
    started = time.perf_counter()
    try:
        with urllib.request.urlopen(BASE + path, timeout=10) as response:
            body = response.read()
            status = response.status
    except urllib.error.HTTPError as error:
        body = error.read()
        status = error.code
    elapsed = time.perf_counter() - started
    return status, body, elapsed


def main():
    checks = ["/health", "/health/ready"]
    paths = [checks[i % len(checks)] for i in range(REQUESTS)]
    with concurrent.futures.ThreadPoolExecutor(max_workers=WORKERS) as pool:
        results = list(pool.map(request, paths))
    bad = [(status, body[:100]) for status, body, _ in results if status != 200]
    if bad:
        raise SystemExit(f"load smoke failed: {len(bad)} non-200 responses: {bad[:3]}")
    durations = sorted(elapsed for _, _, elapsed in results)
    p95 = durations[max(0, int(len(durations) * 0.95) - 1)]
    print(f"load smoke: PASS requests={len(results)} workers={WORKERS} p95={p95:.3f}s")


if __name__ == "__main__":
    main()
