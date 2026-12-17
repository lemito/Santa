#!/usr/bin/env python3
"""Small live security smoke; never prints credentials or response bodies."""
import os
import http.client
import urllib.parse
import sys
import urllib.error
import urllib.request

BASE = os.environ.get("SANTA_TEST_URL", "http://127.0.0.1:5080").rstrip("/")
RATE = int(os.environ.get("SANTA_SECURITY_RATE_LIMIT", "20"))
REQUEST_LIMIT = int(os.environ.get("SANTA_SECURITY_REQUEST_LIMIT", str(1 << 20)))


def request(path, method="GET", data=b"", headers=None):
    req = urllib.request.Request(BASE + path, data=data, method=method, headers=headers or {})
    try:
        with urllib.request.urlopen(req, timeout=5) as response:
            return response.status, dict(response.headers)
    except urllib.error.HTTPError as error:
        return error.code, dict(error.headers)


def main():
    for path in ("/health", "/health/ready"):
        status, _ = request(path)
        assert status == 200, f"{path}: expected 200, got {status}"

    status, _ = request("/account/login", "POST", b"email=x%40invalid.test&password=x", {"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://invalid.example"})
    assert status == 403, f"cross-origin login expected 403, got {status}"

    statuses = []
    for _ in range(RATE + 2):
        status, headers = request(
            "/account/login", "POST", b"email=security-smoke%40invalid.test&password=not-a-real-password",
            {"Content-Type": "application/x-www-form-urlencoded", "Origin": BASE},
        )
        statuses.append(status)
        if status == 429:
            retry = headers.get("Retry-After", "")
            assert retry.isdigit() and int(retry) > 0, "429 missing positive Retry-After"
            break
    assert 429 in statuses, "login burst did not produce 429"

    status, _ = request("/api/games", "GET")
    assert status == 401, f"anonymous API expected 401, got {status}"

    # Read the early 413 before sending a large body. urllib can otherwise
    # report BrokenPipe when Go rejects Content-Length and closes the socket.
    target = urllib.parse.urlsplit(BASE)
    connection_type = http.client.HTTPSConnection if target.scheme == "https" else http.client.HTTPConnection
    connection = connection_type(target.hostname, target.port, timeout=5)
    try:
        connection.putrequest("POST", target.path.rstrip("/") + "/health")
        connection.putheader("Content-Type", "application/octet-stream")
        connection.putheader("Content-Length", str(REQUEST_LIMIT + 1))
        connection.endheaders()
        response = connection.getresponse()
        status = response.status
        response.read()
    finally:
        connection.close()
    assert status == 413, f"oversized body expected 413, got {status}"
    print("security smoke: PASS")


if __name__ == "__main__":
    try:
        main()
    except (AssertionError, OSError, urllib.error.URLError) as error:
        print(f"security smoke: FAIL ({type(error).__name__})", file=sys.stderr)
        sys.exit(1)
