#!/usr/bin/env python3
import json
import re
import sys
from pathlib import Path


version = sys.argv[1]
root = Path(__file__).resolve().parents[2]
dist = root / "dist"
checksums_path = dist / f"mestrion_{version}_checksums.txt"
checksums = {}
for line in checksums_path.read_text(encoding="utf-8").splitlines():
    digest, filename = line.split(maxsplit=1)
    checksums[filename.lstrip("*")] = digest

packages = dist

formula = (root / "packaging/homebrew/mestrion.rb").read_text(encoding="utf-8")
formula = re.sub(r'version "[^"]+"', f'version "{version}"', formula)
formula_lines = formula.splitlines()
asset = None
for index, line in enumerate(formula_lines):
    match = re.search(r'(mestrion_[^"]+\.tar\.gz)', line)
    if match:
        asset = match.group(1).replace("#{version}", version)
    if 'sha256 "' in line:
        if not asset or asset not in checksums:
            raise SystemExit(f"missing checksum for Homebrew asset {asset}")
        formula_lines[index] = re.sub(r'[0-9a-f]{64}', checksums[asset], line)
(packages / "mestrion.rb").write_text("\n".join(formula_lines) + "\n", encoding="utf-8")

scoop = json.loads((root / "packaging/scoop/mestrion.json").read_text(encoding="utf-8"))
scoop["version"] = version
for arch in ("64bit", "arm64"):
    item = scoop["architecture"][arch]
    item["url"] = re.sub(r"v[\d.]+/", f"v{version}/", item["url"])
    item["url"] = re.sub(r"mestrion_[\d.]+_", f"mestrion_{version}_", item["url"])
    filename = item["url"].rsplit("/", 1)[-1]
    if filename not in checksums:
        raise SystemExit(f"missing checksum for Scoop asset {filename}")
    item["hash"] = checksums[filename]
(packages / "mestrion-scoop.json").write_text(json.dumps(scoop, indent=2) + "\n", encoding="utf-8")

aur = (root / "packaging/aur/PKGBUILD").read_text(encoding="utf-8")
aur = re.sub(r"^pkgver=.*$", f"pkgver={version}", aur, flags=re.MULTILINE)
for variable, filename in (
    ("sha256sums_x86_64", f"mestrion_{version}_linux_amd64.tar.gz"),
    ("sha256sums_aarch64", f"mestrion_{version}_linux_arm64.tar.gz"),
):
    if filename not in checksums:
        raise SystemExit(f"missing checksum for AUR asset {filename}")
    aur = re.sub(rf"^{variable}=\('[0-9a-f]+'\)$", f"{variable}=('{checksums[filename]}')", aur, flags=re.MULTILINE)
(packages / "PKGBUILD").write_text(aur, encoding="utf-8")
