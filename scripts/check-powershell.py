#!/usr/bin/env python3
"""Check the structure of every GuacWin PowerShell script.

The build machine has no Windows and no usable PowerShell runtime, so the real
parser cannot run here. This checker tokenises each .ps1 the way PowerShell
does (strings, here-strings, comments and backtick escapes) and verifies that
every bracket is closed and every string and here-string is terminated. It
catches the mistakes that break a script at start-up: a missing brace, an
unterminated quote, a stray closing bracket.

    python3 scripts/check-powershell.py [ROOT]

Exit code 0 means every file looks structurally sound.
"""

from __future__ import annotations

import os
import sys

SKIP_DIRS = {".git", "dist", "runtime", "data", ".build-tools", "node_modules"}


class Problem(Exception):
    pass


def check_file(path: str) -> list[str]:
    text = open(path, encoding="utf-8-sig", errors="replace").read()
    # Normalise line endings but keep the line count stable.
    text = text.replace("\r\n", "\n").replace("\r", "\n")
    lines = text.split("\n")

    stack: list[tuple[str, int]] = []
    problems: list[str] = []
    in_here: str | None = None
    here_start = 0

    pairs = {")": "(", "]": "[", "}": "{"}

    for lineno, raw in enumerate(lines, 1):
        line = raw
        i = 0
        n = len(line)

        if in_here is not None:
            stripped = line.strip()
            if stripped == in_here:
                in_here = None
            continue

        # A here-string opener must be followed only by whitespace.
        opener_match = None
        while i < n:
            ch = line[i]

            # Line comment
            if ch == "#" and (i == 0 or line[i - 1] in " \t;({}"):
                break

            # Block comment
            if line.startswith("<#", i):
                end = line.find("#>", i + 2)
                if end >= 0:
                    i = end + 2
                    continue
                # The block comment continues on later lines.
                in_block = True
                i = n
                # Scan following lines for the end.
                for j in range(lineno, len(lines)):
                    if "#>" in lines[j]:
                        in_block = False
                        break
                if in_block:
                    problems.append("line %d: ブロックコメント <# が閉じていません" % lineno)
                break

            # Here-string opener: @' or @" followed only by whitespace
            if ch == "@" and i + 1 < n and line[i + 1] in "'\"":
                rest = line[i + 2:].strip()
                if rest == "":
                    opener_match = "@" + line[i + 1]
                    break

            # Single quoted string
            if ch == "'":
                j = i + 1
                closed = False
                while j < n:
                    if line[j] == "'":
                        if j + 1 < n and line[j + 1] == "'":
                            j += 2
                            continue
                        closed = True
                        break
                    j += 1
                if not closed:
                    problems.append("line %d: 単一引用符の文字列が閉じていません" % lineno)
                    i = n
                    break
                i = j + 1
                continue

            # Double quoted string
            if ch == '"':
                j = i + 1
                closed = False
                while j < n:
                    c = line[j]
                    if c == "`":
                        j += 2
                        continue
                    if c == '"':
                        if j + 1 < n and line[j + 1] == '"':
                            j += 2
                            continue
                        closed = True
                        break
                    j += 1
                if not closed:
                    problems.append("line %d: 二重引用符の文字列が閉じていません" % lineno)
                    i = n
                    break
                i = j + 1
                continue

            if ch in "([{":
                stack.append((ch, lineno))
            elif ch in ")]}":
                if not stack or stack[-1][0] != pairs[ch]:
                    problems.append("line %d: 対応しない %s があります" % (lineno, ch))
                else:
                    stack.pop()
            i += 1

        if opener_match is not None:
            in_here = opener_match
            here_start = lineno

    if in_here is not None:
        problems.append("line %d: ヒアストリング %s が閉じていません" % (here_start, in_here))
    for opener, lineno in stack:
        problems.append("line %d: 対応する閉じ括弧がない %s があります" % (lineno, opener))
    return problems


def main() -> int:
    root = sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    files: list[str] = []
    for base, dirs, names in os.walk(root):
        dirs[:] = sorted(d for d in dirs if d not in SKIP_DIRS)
        for name in sorted(names):
            if name.lower().endswith(".ps1"):
                files.append(os.path.join(base, name))

    bad = 0
    for path in files:
        try:
            problems = check_file(path)
        except Problem as exc:
            problems = [str(exc)]
        if problems:
            bad += 1
            print("NG %s" % os.path.relpath(path, root))
            for line in problems:
                print("   " + line)
        else:
            print("OK %s" % os.path.relpath(path, root))
    print()
    if bad:
        print("PowerShell の検査で %d 件のファイルに問題があります" % bad)
        return 1
    print("PowerShell の構造検査: %d ファイルすべて OK" % len(files))
    return 0


if __name__ == "__main__":
    sys.exit(main())
