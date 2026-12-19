#!/usr/bin/env python3
import hashlib
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]
VERSION = "9.8.7"
ASSETS = (
    f"mestrion_{VERSION}_darwin_amd64.tar.gz",
    f"mestrion_{VERSION}_darwin_arm64.tar.gz",
    f"mestrion_{VERSION}_linux_amd64.tar.gz",
    f"mestrion_{VERSION}_linux_arm64.tar.gz",
    f"mestrion_{VERSION}_windows_amd64.zip",
    f"mestrion_{VERSION}_windows_arm64.zip",
)


class GeneratePackagesTest(unittest.TestCase):
    def test_renders_version_checksums_and_aliases(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            shutil.copytree(ROOT / "packaging", root / "packaging")
            scripts = root / ".github/scripts"
            scripts.mkdir(parents=True)
            shutil.copy(ROOT / ".github/scripts/generate-packages.py", scripts)
            dist = root / "dist"
            dist.mkdir()
            checksum_lines = []
            hashes = {}
            for asset in ASSETS:
                digest = hashlib.sha256(asset.encode()).hexdigest()
                checksum_lines.append(f"{digest}  {asset}")
                hashes[asset] = digest
            (dist / f"mestrion_{VERSION}_checksums.txt").write_text("\n".join(checksum_lines) + "\n")

            subprocess.run(
                ["python3", str(scripts / "generate-packages.py"), VERSION],
                cwd=root,
                check=True,
            )

            formula = (dist / "mestrion.rb").read_text()
            self.assertIn(f'version "{VERSION}"', formula)
            self.assertIn(hashes[ASSETS[0]], formula)
            self.assertIn('bin.install_symlink "mestrion" => "msn"', formula)

            scoop = (dist / "mestrion-scoop.json").read_text()
            self.assertIn(f'"version": "{VERSION}"', scoop)
            self.assertIn(hashes[ASSETS[4]], scoop)
            self.assertIn('"msn"', scoop)

            aur = (dist / "PKGBUILD").read_text()
            self.assertIn(f"pkgver={VERSION}", aur)
            self.assertIn(hashes[ASSETS[2]], aur)
            self.assertIn(hashes[ASSETS[3]], aur)
            self.assertIn('ln -s mestrion "$pkgdir/usr/bin/msn"', aur)


if __name__ == "__main__":
    unittest.main()
