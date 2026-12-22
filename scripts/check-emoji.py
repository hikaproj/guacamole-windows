#!/usr/bin/env python3
"""Fail if the GuacWin tree contains an emoji.

The project keeps its source, UI, documentation, installer, release notes and
commit messages free of emoji. This check walks the text files of the
repository and reports every code point that belongs to an emoji block.

    python3 scripts/check-emoji.py [ROOT]

Exit code 0 means no emoji was found.
"""

from __future__ import annotations

import os
import sys

TEXT_EXTENSIONS = (
    ".md", ".go", ".ps1", ".sh", ".py", ".nsi", ".html", ".css", ".js",
    ".json", ".xml", ".properties", ".bat", ".cmd", ".txt", ".svg", ".mod",
    ".yml", ".yaml", ".sum", ".gitignore", ".gitattributes",
)

SKIP_DIRS = {".git", "dist", "runtime", "data", ".build-tools"}

# Variation selectors and the zero width joiner are not emoji by themselves.
ALLOWED = {0xFE0F, 0x200D}

EMOJI_RANGES = (
    (0x1F300, 0x1FAFF),
    (0x1F000, 0x1F2FF),
    (0x2600, 0x27BF),
    (0x2B00, 0x2BFF),
    (0x1F1E6, 0x1F1FF),
)

EXTRA = {0x203C, 0x2049, 0x2122, 0x2139}


def is_emoji(cp: int) -> bool:
    if cp in ALLOWED:
        return False
    if cp in EXTRA:
        return True
    return any(lo <= cp <= hi for lo, hi in EMOJI_RANGES)


def main() -> int:
    root = sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    bad: list[str] = []
    checked = 0
    for base, dirs, files in os.walk(root):
        dirs[:] = sorted(d for d in dirs if d not in SKIP_DIRS)
        for name in sorted(files):
            if not name.endswith(TEXT_EXTENSIONS):
                continue
            path = os.path.join(base, name)
            try:
                text = open(path, encoding="utf-8").read()
            except (UnicodeDecodeError, OSError):
                continue
            checked += 1
            for lineno, line in enumerate(text.splitlines(), 1):
                for ch in line:
                    if is_emoji(ord(ch)):
                        bad.append("%s:%d: U+%04X %s" % (os.path.relpath(path, root), lineno, ord(ch), ch))
    if bad:
        print("\n".join(bad[:80]))
        print("emoji found: %d" % len(bad))
        return 1
    print("emoji check passed (%d files)" % checked)
    return 0


if __name__ == "__main__":
    sys.exit(main())
