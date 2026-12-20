#!/usr/bin/env python3
import argparse
from pathlib import Path

from release_artifacts import verify_release_artifacts


def main():
    parser = argparse.ArgumentParser(description="Validate release archives and checksums.")
    parser.add_argument("version", help="release version without the leading v")
    parser.add_argument("--dist", type=Path, default=Path("dist"))
    args = parser.parse_args()

    native_tested = verify_release_artifacts(args.dist, args.version)
    print(f"Verified six release archives and SHA-256 checksums in {args.dist}.")
    if native_tested:
        print("Native release binary --version smoke test passed.")
    else:
        print("No matching native release binary was available for execution.")


if __name__ == "__main__":
    main()
