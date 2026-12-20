#!/usr/bin/env python3
import hashlib
import platform
import re
import stat
import subprocess
import tarfile
import tempfile
import zipfile
from pathlib import Path, PurePosixPath


PLATFORMS = (
    ("darwin", "amd64"),
    ("darwin", "arm64"),
    ("linux", "amd64"),
    ("linux", "arm64"),
    ("windows", "amd64"),
    ("windows", "arm64"),
)


def expected_archives(version):
    if not re.fullmatch(r"\d+\.\d+\.\d+", version):
        raise ValueError(f"invalid release version: {version}")
    archives = {}
    for os_name, arch in PLATFORMS:
        extension = ".zip" if os_name == "windows" else ".tar.gz"
        archives[f"mestrion_{version}_{os_name}_{arch}{extension}"] = (os_name, arch)
    return archives


def read_checksums(path, expected_names):
    checksums = {}
    for line_number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        fields = line.split(maxsplit=1)
        if len(fields) != 2 or not re.fullmatch(r"[0-9a-fA-F]{64}", fields[0]):
            raise ValueError(f"invalid checksum entry at {path}:{line_number}")
        filename = fields[1].lstrip("*").strip()
        if filename in checksums:
            raise ValueError(f"duplicate checksum for {filename}")
        checksums[filename] = fields[0].lower()

    if set(checksums) != expected_names:
        missing = sorted(expected_names - checksums.keys())
        unexpected = sorted(checksums.keys() - expected_names)
        raise ValueError(f"checksum manifest mismatch; missing={missing}, unexpected={unexpected}")
    return checksums


def archive_contents(path, os_name):
    binary_name = "mestrion.exe" if os_name == "windows" else "mestrion"
    expected_files = {
        f"mestrion/{binary_name}",
        "mestrion/LICENSE",
        "mestrion/README.md",
    }
    expected_directories = {"mestrion"}
    files = set()
    directories = set()
    binary_data = None
    executable = False

    def add_file(name, data, mode=0):
        nonlocal binary_data, executable
        if name in files or name in directories:
            raise ValueError(f"duplicate archive entry {name} in {path.name}")
        files.add(name)
        if name == f"mestrion/{binary_name}":
            binary_data = data
            executable = bool(mode & 0o111)

    if os_name == "windows":
        with zipfile.ZipFile(path) as archive:
            for entry in archive.infolist():
                name = entry.filename.rstrip("/")
                if not name:
                    continue
                if name.startswith("/") or ".." in PurePosixPath(name).parts:
                    raise ValueError(f"unsafe archive path {entry.filename!r} in {path.name}")
                mode = entry.external_attr >> 16
                if entry.is_dir():
                    if name in directories or name in files:
                        raise ValueError(f"duplicate archive entry {name} in {path.name}")
                    directories.add(name)
                else:
                    if stat.S_ISLNK(mode):
                        raise ValueError(f"symlink archive entry {name} in {path.name}")
                    add_file(name, archive.read(entry), mode)
    else:
        with tarfile.open(path, "r:gz") as archive:
            for entry in archive.getmembers():
                name = entry.name.rstrip("/")
                if not name:
                    continue
                if name.startswith("/") or ".." in PurePosixPath(name).parts:
                    raise ValueError(f"unsafe archive path {entry.name!r} in {path.name}")
                if entry.isdir():
                    if name in directories or name in files:
                        raise ValueError(f"duplicate archive entry {name} in {path.name}")
                    directories.add(name)
                elif entry.isfile():
                    stream = archive.extractfile(entry)
                    if stream is None:
                        raise ValueError(f"cannot read archive entry {name} in {path.name}")
                    add_file(name, stream.read(), entry.mode)
                else:
                    raise ValueError(f"unsupported archive entry {name} in {path.name}")

    if files != expected_files or directories != expected_directories:
        raise ValueError(
            f"unexpected contents in {path.name}; "
            f"files={sorted(files)}, directories={sorted(directories)}"
        )
    if os_name != "windows" and not executable:
        raise ValueError(f"binary is not executable in {path.name}")
    return binary_data


def native_platform():
    os_name = {
        "Darwin": "darwin",
        "Linux": "linux",
        "Windows": "windows",
    }.get(platform.system())
    arch = {
        "AMD64": "amd64",
        "x86_64": "amd64",
        "ARM64": "arm64",
        "aarch64": "arm64",
    }.get(platform.machine())
    if os_name is None or arch is None:
        return None
    return os_name, arch


def verify_release_artifacts(dist, version, run_native=True):
    dist = Path(dist)
    archive_names = expected_archives(version)
    checksum_name = f"mestrion_{version}_checksums.txt"
    checksums = read_checksums(dist / checksum_name, set(archive_names))
    native = native_platform() if run_native else None
    native_tested = False

    for filename, (os_name, arch) in archive_names.items():
        path = dist / filename
        if not path.is_file():
            raise ValueError(f"release archive is missing: {path}")
        hasher = hashlib.sha256()
        with path.open("rb") as archive_file:
            while chunk := archive_file.read(1024 * 1024):
                hasher.update(chunk)
        digest = hasher.hexdigest()
        if digest != checksums[filename]:
            raise ValueError(f"checksum mismatch for {filename}")
        binary_data = archive_contents(path, os_name)

        if native == (os_name, arch):
            with tempfile.TemporaryDirectory(prefix="mestrion-release-smoke-") as temp:
                binary_name = "mestrion.exe" if os_name == "windows" else "mestrion"
                binary = Path(temp) / binary_name
                binary.write_bytes(binary_data)
                if os_name != "windows":
                    binary.chmod(0o755)
                result = subprocess.run(
                    [str(binary), "--version"],
                    check=True,
                    capture_output=True,
                    text=True,
                    timeout=15,
                )
                tag = version if version.startswith("v") else f"v{version}"
                if tag not in result.stdout:
                    raise ValueError(
                        f"{filename} reports an unexpected version: {result.stdout.strip()!r}"
                    )
            native_tested = True

    if run_native and native is not None and not native_tested:
        raise ValueError(f"no release archive matches the runner platform {native}")
    return native_tested
