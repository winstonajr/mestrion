#!/usr/bin/env python3
import hashlib
import io
import os
import shutil
import subprocess
import tarfile
import tempfile
import unittest
import zipfile
from pathlib import Path

from release_artifacts import PLATFORMS, native_platform, verify_release_artifacts


ROOT = Path(__file__).resolve().parents[2]
VERSION = "9.8.7"
TAG = f"v{VERSION}"


def archive_members(os_name):
    binary_name = "mestrion.exe" if os_name == "windows" else "mestrion"
    return {
        f"mestrion/{binary_name}": (
            b"#!/bin/sh\nprintf 'mestrion v9.8.7\\n'\n"
            if os_name != "windows"
            else b"windows-binary-fixture"
        ),
        "mestrion/LICENSE": b"fixture license",
        "mestrion/README.md": b"fixture readme",
    }


def create_archive(path, os_name, extra_files=None):
    members = archive_members(os_name)
    members.update(extra_files or {})
    if os_name == "windows":
        with zipfile.ZipFile(path, "w") as archive:
            archive.writestr("mestrion/", "")
            for name, data in members.items():
                archive.writestr(name, data)
        return

    with tarfile.open(path, "w:gz") as archive:
        root = tarfile.TarInfo("mestrion")
        root.type = tarfile.DIRTYPE
        root.mode = 0o755
        archive.addfile(root)
        for name, data in members.items():
            entry = tarfile.TarInfo(name)
            entry.mode = 0o755 if name.endswith("/mestrion") else 0o644
            entry.size = len(data)
            archive.addfile(entry, io.BytesIO(data))


def write_fixture_dist(dist, extra_files=None):
    dist.mkdir(parents=True, exist_ok=True)
    hashes = []
    for os_name, arch in PLATFORMS:
        extension = ".zip" if os_name == "windows" else ".tar.gz"
        filename = f"mestrion_{VERSION}_{os_name}_{arch}{extension}"
        create_archive(dist / filename, os_name, extra_files if os_name == "linux" and arch == "amd64" else None)
        hashes.append(f"{hashlib.sha256((dist / filename).read_bytes()).hexdigest()}  {filename}")
    (dist / f"mestrion_{VERSION}_checksums.txt").write_text(
        "\n".join(hashes) + "\n", encoding="utf-8"
    )


class ReleaseArtifactsTest(unittest.TestCase):
    def test_verifies_all_archives_and_checksums(self):
        with tempfile.TemporaryDirectory() as temp:
            dist = Path(temp) / "dist"
            write_fixture_dist(dist)
            self.assertFalse(verify_release_artifacts(dist, VERSION, run_native=False))

    def test_rejects_corrupted_checksum(self):
        with tempfile.TemporaryDirectory() as temp:
            dist = Path(temp) / "dist"
            write_fixture_dist(dist)
            checksums = dist / f"mestrion_{VERSION}_checksums.txt"
            lines = checksums.read_text(encoding="utf-8").splitlines()
            lines[0] = f"{'0' * 64}  {lines[0].split(maxsplit=1)[1]}"
            checksums.write_text("\n".join(lines) + "\n", encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "checksum mismatch"):
                verify_release_artifacts(dist, VERSION, run_native=False)

    def test_runs_native_binary_version(self):
        if native_platform() != ("linux", "amd64"):
            self.skipTest("the fixture executable is a Linux amd64 shell script")
        with tempfile.TemporaryDirectory() as temp:
            dist = Path(temp) / "dist"
            write_fixture_dist(dist)
            self.assertTrue(verify_release_artifacts(dist, VERSION))

    def test_rejects_archive_with_unexpected_entries(self):
        with tempfile.TemporaryDirectory() as temp:
            dist = Path(temp) / "dist"
            write_fixture_dist(dist, {"mestrion/extra": b"unexpected"})
            with self.assertRaisesRegex(ValueError, "unexpected contents"):
                verify_release_artifacts(dist, VERSION, run_native=False)

    def test_shell_installer_verifies_checksum_and_preserves_existing_alias(self):
        if os.name != "posix" or shutil.which("sh") is None:
            self.skipTest("the shell installer test requires POSIX sh")

        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            fixtures = root / "fixtures"
            fixtures.mkdir()
            asset = f"mestrion_{VERSION}_linux_amd64.tar.gz"
            archive = fixtures / asset
            create_archive(archive, "linux")
            checksums_name = f"mestrion_{VERSION}_checksums.txt"
            checksum = hashlib.sha256(archive.read_bytes()).hexdigest()
            (fixtures / checksums_name).write_text(
                f"{checksum}  {asset}\n", encoding="utf-8"
            )

            mock_bin = root / "mock-bin"
            mock_bin.mkdir()
            curl = mock_bin / "curl"
            curl.write_text(
                f"""#!/bin/sh
set -eu
output=
url=
while [ "$#" -gt 0 ]; do
    case "$1" in
        -o) output="$2"; shift 2 ;;
        *) url="$1"; shift ;;
    esac
done
case "$url" in
    *{asset}) cp "$FIXTURE_DIR/{asset}" "$output" ;;
    *{checksums_name}) cp "$FIXTURE_DIR/{checksums_name}" "$output" ;;
    *) exit 22 ;;
esac
""",
                encoding="utf-8",
            )
            curl.chmod(0o755)

            install_dir = root / "install"
            install_dir.mkdir()
            alias = install_dir / "msn"
            alias.write_text("existing command", encoding="utf-8")
            env = os.environ.copy()
            env.update(
                {
                    "FIXTURE_DIR": str(fixtures),
                    "HOME": str(root),
                    "MESTRION_INSTALL_DIR": str(install_dir),
                    "MESTRION_VERSION": TAG,
                    "PATH": os.pathsep.join((str(mock_bin), env["PATH"])),
                }
            )
            result = subprocess.run(
                ["sh", str(ROOT / "install.sh")],
                capture_output=True,
                text=True,
                env=env,
                timeout=30,
            )
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertTrue((install_dir / "mestrion").is_file())
            self.assertEqual(alias.read_text(encoding="utf-8"), "existing command")
            version = subprocess.run(
                [str(install_dir / "mestrion"), "--version"],
                check=True,
                capture_output=True,
                text=True,
            )
            self.assertIn(TAG, version.stdout)

            (fixtures / checksums_name).write_text(
                f"{'0' * 64}  {asset}\n", encoding="utf-8"
            )
            failed_install_dir = root / "bad-checksum-install"
            failed = subprocess.run(
                ["sh", str(ROOT / "install.sh")],
                capture_output=True,
                text=True,
                env={**env, "MESTRION_INSTALL_DIR": str(failed_install_dir)},
                timeout=30,
            )
            self.assertNotEqual(failed.returncode, 0)
            self.assertIn("checksum inválido", failed.stderr)
            self.assertFalse((failed_install_dir / "mestrion").exists())


if __name__ == "__main__":
    unittest.main()
