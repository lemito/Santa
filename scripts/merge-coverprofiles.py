#!/usr/bin/env python3
import sys
from pathlib import Path

if len(sys.argv) < 3:
    raise SystemExit("usage: merge-coverprofiles.py output profile...")
out = Path(sys.argv[1])
profiles = [Path(p) for p in sys.argv[2:]]
mode = None
blocks = {}
for profile in profiles:
    for line in profile.read_text().splitlines():
        if line.startswith("mode:"):
            current = line
            if mode is None:
                mode = line
            elif mode != line:
                raise SystemExit("coverage profiles use different modes")
            continue
        if not line or line.startswith("mode:"):
            continue
        parts = line.split()
        if len(parts) != 3:
            continue
        key = tuple(parts[:2])
        blocks[key] = blocks.get(key, 0) + int(parts[2])
if mode is None:
    raise SystemExit("no coverage profile found")
out.write_text(mode + "\n" + "\n".join(f"{a} {b} {count}" for (a, b), count in sorted(blocks.items())) + "\n")
