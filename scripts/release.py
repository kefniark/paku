"""Build GitHub release assets with 'mise run release' from the repository root."""

import hashlib
import os
from pathlib import Path
from subprocess import check_output, run
from tempfile import TemporaryDirectory
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

ZIG = Path("decoders/zig")
DIST = Path("dist")

# Public download names, Go target names and Zig target names.
SYSTEMS = [
    ("linux", "linux", "linux-gnu"),
    ("macos", "darwin", "macos"),
    ("windows", "windows", "windows-msvc"),
]
ARCHES = [("x64", "amd64", "x86_64"), ("arm64", "arm64", "aarch64")]


def archive(output, files):
    """Keep executable permissions and omit build machine timestamps and paths."""
    with ZipFile(output, "w") as package:
        for name, path in {"LICENSE": Path("LICENSE"), **files}.items():
            entry = ZipInfo(name)
            entry.create_system = 3  # Unix permissions, including when built on Windows.
            mode = 0o755 if name in ("paku", "paku.exe") else 0o644
            entry.external_attr = (0o100000 | mode) << 16
            package.writestr(entry, path.read_bytes(), compress_type=ZIP_DEFLATED)


def build(work):
    go_license = Path(check_output(["go", "env", "GOROOT"], text=True).strip()) / "LICENSE"
    native = {"include/paku.h": ZIG / "paku.h", "README.txt": ZIG / "linking.txt"}
    for system, goos, zig_os in SYSTEMS:
        for arch, goarch, zig_arch in ARCHES:
            target = f"{system}-{arch}"
            print(f"Building {target}", flush=True)
            binary = "paku.exe" if system == "windows" else "paku"
            run(
                ["go", "build", "-trimpath", "-ldflags=-s -w", "-o", work / binary, "./cmd/paku"],
                env=dict(os.environ, GOOS=goos, GOARCH=goarch, CGO_ENABLED="0"),
                check=True,
            )
            archive(work / f"paku-cli-{target}.zip", {binary: work / binary, "GO-LICENSE": go_license})

            # Keep the packaged library usable on older CPUs than the build host.
            prefix = work / target
            run(
                ["zig", "build", f"-Dtarget={zig_arch}-{zig_os}", "-Dcpu=baseline",
                 "-Doptimize=fast", "-Dstrip=true", "--prefix", prefix],
                cwd=ZIG,
                check=True,
            )
            library = "paku.lib" if system == "windows" else "libpaku.a"
            native[f"lib/{target}/{library}"] = prefix / "lib" / library

    archive(work / "paku-c.zip", native)
    notice = work / "paku.wasm.LICENSE.txt"
    notice.write_bytes(Path("LICENSE").read_bytes())
    assets = sorted(work.glob("*.zip")) + [ZIG / "zig-out/bin/paku.wasm", notice]
    DIST.mkdir(exist_ok=True)
    hashes = []
    for asset in assets:
        data = asset.read_bytes()
        (DIST / asset.name).write_bytes(data)
        hashes.append(f"{hashlib.sha256(data).hexdigest()}  {asset.name}\n")
    (DIST / "SHA256SUMS").write_text("".join(hashes), encoding="ascii", newline="\n")


if __name__ == "__main__":
    with TemporaryDirectory() as directory:
        build(Path(directory).resolve())
