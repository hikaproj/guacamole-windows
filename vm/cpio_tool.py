#!/usr/bin/env python3
"""Minimal newc cpio archive tool used by build-guacd-image.sh.

The Linux kernel unpacker only understands the "newc" (SVR4) format for
initramfs images. GNU cpio is not installed everywhere, so this script provides
the two operations GuacWin needs, with nothing but the Python standard library.

    python3 cpio_tool.py unpack initramfs.cpio.gz outdir/
    python3 cpio_tool.py pack   outdir/ initramfs.cpio.gz

Hard links are reproduced as regular files; device nodes are ignored (the guest
mounts devtmpfs instead). Symlinks, directories and permissions are preserved.
"""

from __future__ import annotations

import gzip
import os
import stat
import sys

MAGIC = b"070701"
HEADER_LEN = 110


def _pad(out, n: int) -> None:
    if n % 4:
        out.write(b"\x00" * (4 - n % 4))


def _open_read(archive: str):
    """Open an archive, detecting gzip by its magic bytes (not by extension)."""
    with open(archive, "rb") as probe:
        magic = probe.read(2)
    if magic == b"\x1f\x8b":
        return gzip.open(archive, "rb")
    return open(archive, "rb")


def unpack(archive: str, target: str) -> int:
    with _open_read(archive) as fh:
        data = fh.read()

    count = 0
    pos = 0
    while pos + HEADER_LEN <= len(data):
        if data[pos : pos + 6] != MAGIC:
            raise SystemExit("cpio: ヘッダーが不正です (offset %d)" % pos)
        fields = [int(data[pos + 6 + i * 8 : pos + 14 + i * 8], 16) for i in range(13)]
        mode, filesize, namesize = fields[1], fields[6], fields[11]
        name_end = pos + HEADER_LEN + namesize - 1
        name = data[pos + HEADER_LEN : name_end].decode("utf-8", "replace")
        pos = pos + HEADER_LEN + namesize
        if pos % 4:
            pos += 4 - pos % 4
        if name == "TRAILER!!!":
            break
        body = data[pos : pos + filesize]
        pos += filesize
        if pos % 4:
            pos += 4 - pos % 4

        path = os.path.join(target, name.lstrip("/"))
        kind = stat.S_IFMT(mode)
        if kind == stat.S_IFDIR:
            os.makedirs(path, exist_ok=True)
        elif kind == stat.S_IFLNK:
            os.makedirs(os.path.dirname(path), exist_ok=True)
            link = body.decode("utf-8", "replace")
            if os.path.islink(path) or os.path.exists(path):
                os.remove(path)
            os.symlink(link, path)
        elif kind == stat.S_IFREG:
            os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
            with open(path, "wb") as out:
                out.write(body)
            os.chmod(path, stat.S_IMODE(mode))
        else:
            # Character or block device: the guest uses devtmpfs instead.
            continue
        count += 1
    return count


def pack(source: str, archive: str) -> int:
    entries = []
    source = os.path.abspath(source)
    for root, dirs, files in os.walk(source):
        dirs.sort()
        for name in sorted(dirs) + sorted(files):
            full = os.path.join(root, name)
            rel = os.path.relpath(full, source).replace(os.sep, "/")
            entries.append((rel, full))
    entries.sort(key=lambda item: item[0])

    out = gzip.open(archive, "wb", compresslevel=9) if archive.endswith(".gz") else open(archive, "wb")
    try:
        ino = 1
        # Directories first so that the archive is well formed.
        for rel, full in entries:
            ino = _write(out, rel, full, ino)
        _write(out, "TRAILER!!!", None, 0)
    finally:
        out.close()
    return len(entries)


def _write(out, name: str, full: str | None, ino: int) -> int:
    name_bytes = name.encode("utf-8") + b"\x00"
    if full is None:
        mode, body, nlink = 0, b"", 1
    else:
        st = os.lstat(full)
        mode = st.st_mode
        nlink = 1
        if stat.S_ISLNK(mode):
            try:
                body = os.readlink(full).encode("utf-8")
            except OSError:
                body = b""
        elif stat.S_ISREG(mode):
            with open(full, "rb") as fh:
                body = fh.read()
        else:
            body = b""
    header = MAGIC + b"".join(
        b"%08X" % value
        for value in (
            ino,
            mode,
            0,          # uid
            0,          # gid
            nlink,
            int(os.lstat(full).st_mtime) if full else 0,
            len(body),
            0,          # devmajor
            0,          # devminor
            0,          # rdevmajor
            0,          # rdevminor
            len(name_bytes),
            0,          # check
        )
    )
    assert len(header) == HEADER_LEN, len(header)
    out.write(header)
    out.write(name_bytes)
    _pad(out, HEADER_LEN + len(name_bytes))
    out.write(body)
    _pad(out, len(body))
    return ino + 1


def main(argv: list[str]) -> int:
    if len(argv) != 4 or argv[1] not in ("pack", "unpack"):
        print(__doc__)
        return 2
    if argv[1] == "unpack":
        count = unpack(argv[2], argv[3])
        print("展開: %s -> %s (%d エントリ)" % (argv[2], argv[3], count))
    else:
        count = pack(argv[2], argv[3])
        print("作成: %s (%d エントリ)" % (argv[3], count))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
