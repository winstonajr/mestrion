#!/usr/bin/env python3
"""Fail when the measured Go statement coverage falls below the project floor."""

import argparse
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("profile", type=Path)
    parser.add_argument("--minimum", type=float, default=65.0)
    args = parser.parse_args()

    statements = 0
    covered = 0
    with args.profile.open(encoding="utf-8") as profile:
        next(profile, None)
        for line in profile:
            fields = line.split()
            if len(fields) != 3:
                raise ValueError(f"invalid coverage record: {line.rstrip()}")
            count, hits = int(fields[1]), int(fields[2])
            statements += count
            if hits:
                covered += count

    if statements == 0:
        raise ValueError("coverage profile contains no statements")
    percent = covered * 100 / statements
    print(f"Statement coverage: {percent:.1f}% (minimum {args.minimum:.1f}%)")
    if percent < args.minimum:
        raise SystemExit(1)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
