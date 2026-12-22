#!/usr/bin/env python3
"""Generate GuacWin icon assets.

Creates two kinds of output, both completely emoji-free:

* assets/icons/*.svg  - hand-drawn, single-colour UI icons (24x24 grid, stroke based).
* assets/guacwin.ico  - Windows application icon (16/32/48/64/128/256 px).

Run from anywhere:

    python3 assets/tools/make-icons.py

Requires Pillow only for the .ico file. The SVG files are written as plain
text and do not need any dependency.
"""

from __future__ import annotations

import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ASSETS = os.path.dirname(HERE)
ICON_DIR = os.path.join(ASSETS, "icons")

# ---------------------------------------------------------------------------
# SVG icon set
# ---------------------------------------------------------------------------
# Every icon uses a 24x24 view box, no fill (except where noted), a 1.75 stroke
# and the CSS currentColor keyword so the console can theme them.

_HEAD = (
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" '
    'fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" '
    'stroke-linejoin="round" aria-hidden="true">'
)

ICONS: dict[str, str] = {
    # Application mark: a display with four panes and a link arc.
    "app": (
        '<rect x="2.5" y="4" width="19" height="13" rx="2.2"/>'
        '<path d="M8.3 8.4h3.1v3.1H8.3zM12.6 8.4h3.1v3.1h-3.1zM8.3 12.7h3.1v-0.0"/>'
        '<path d="M12.6 12.7h3.1"/>'
        '<path d="M9 21h6M12 17v4"/>'
    ),
    "play": '<path d="M8 5.5l11 6.5-11 6.5z"/>',
    "stop": '<rect x="6" y="6" width="12" height="12" rx="2"/>',
    "restart": (
        '<path d="M20.5 12a8.5 8.5 0 1 1-2.6-6.1"/>'
        '<path d="M20.8 4.2v4.9h-4.9"/>'
    ),
    "dashboard": (
        '<rect x="3" y="3" width="7.5" height="7.5" rx="1.6"/>'
        '<rect x="13.5" y="3" width="7.5" height="7.5" rx="1.6"/>'
        '<rect x="3" y="13.5" width="7.5" height="7.5" rx="1.6"/>'
        '<rect x="13.5" y="13.5" width="7.5" height="7.5" rx="1.6"/>'
    ),
    "connections": (
        '<circle cx="6" cy="6" r="2.6"/><circle cx="18" cy="18" r="2.6"/>'
        '<circle cx="18" cy="6" r="2.6"/>'
        '<path d="M8.6 6h6.8M18 8.6v6.8M16.2 16.6L8 8.4"/>'
    ),
    "settings": (
        '<path d="M4 7h9M17 7h3M4 12h3M11 12h9M4 17h9M17 17h3"/>'
        '<circle cx="15" cy="7" r="2"/><circle cx="9" cy="12" r="2"/>'
        '<circle cx="15" cy="17" r="2"/>'
    ),
    "logs": (
        '<path d="M6 3.5h8.5L19 8v12.5H6z"/><path d="M14 3.5V8h4.5"/>'
        '<path d="M9 12h7M9 15.5h7M9 8.5h2.5"/>'
    ),
    "open": (
        '<path d="M14 4h6v6"/><path d="M20 4l-8.5 8.5"/>'
        '<path d="M18 14.5V19a1.5 1.5 0 0 1-1.5 1.5H5A1.5 1.5 0 0 1 3.5 19V7.5A1.5 1.5 0 0 1 5 6h4.5"/>'
    ),
    "vm": (
        '<rect x="3" y="4" width="18" height="6" rx="1.8"/>'
        '<rect x="3" y="14" width="18" height="6" rx="1.8"/>'
        '<path d="M6.5 7h1M6.5 17h1M10 7h7M10 17h7"/>'
    ),
    "server": (
        '<rect x="3" y="3.5" width="18" height="7" rx="1.8"/>'
        '<rect x="3" y="13.5" width="18" height="7" rx="1.8"/>'
        '<path d="M7 7h.01M7 17h.01M11 7h6M11 17h6"/>'
    ),
    "cpu": (
        '<rect x="6" y="6" width="12" height="12" rx="2"/>'
        '<rect x="9.5" y="9.5" width="5" height="5" rx="1"/>'
        '<path d="M9 3v3M15 3v3M9 18v3M15 18v3M3 9h3M3 15h3M18 9h3M18 15h3"/>'
    ),
    "display": (
        '<rect x="2.5" y="4" width="19" height="12.5" rx="2"/>'
        '<path d="M9 21h6M12 16.5V21"/>'
    ),
    "save": (
        '<path d="M5 3.5h11l3.5 3.5V20a.5.5 0 0 1-.5.5H5A.5.5 0 0 1 4.5 20V4a.5.5 0 0 1 .5-.5z"/>'
        '<path d="M8 3.5v6h7v-6"/><path d="M8 20.5v-6h8v6"/>'
    ),
    "add": '<circle cx="12" cy="12" r="8.5"/><path d="M12 8v8M8 12h8"/>',
    "trash": (
        '<path d="M4 7h16"/><path d="M9.5 7V4.8h5V7"/>'
        '<path d="M6.5 7l1 12.2a1 1 0 0 0 1 .8h7a1 1 0 0 0 1-.8L17.5 7"/>'
        '<path d="M10.5 11v6M13.5 11v6"/>'
    ),
    "check": '<circle cx="12" cy="12" r="8.5"/><path d="M8 12.4l2.8 2.8L16.4 9"/>',
    "warning": (
        '<path d="M12 4.2l8.6 15.1H3.4z"/><path d="M12 9.5v4.2M12 16.6h.01"/>'
    ),
    "info": '<circle cx="12" cy="12" r="8.5"/><path d="M12 11v5.5M12 8h.01"/>',
    "download": (
        '<path d="M12 3.5v10"/><path d="M8.2 9.8L12 13.6l3.8-3.8"/>'
        '<path d="M4.5 16.5v2.6a1.4 1.4 0 0 0 1.4 1.4h12.2a1.4 1.4 0 0 0 1.4-1.4v-2.6"/>'
    ),
    "shield": (
        '<path d="M12 3.2l7 2.6v5.9c0 4.2-2.9 7.2-7 8.9-4.1-1.7-7-4.7-7-8.9V5.8z"/>'
        '<path d="M9 12.2l2.1 2.1L15.2 10"/>'
    ),
    "key": (
        '<circle cx="8" cy="15.5" r="3.6"/>'
        '<path d="M10.6 12.9L19 4.5M16.2 7.3l2 2M13.8 9.7l2 2"/>'
    ),
    "network": (
        '<circle cx="12" cy="12" r="8.5"/><path d="M3.5 12h17"/>'
        '<path d="M12 3.5c2.6 2.4 3.9 5.4 3.9 8.5s-1.3 6.1-3.9 8.5c-2.6-2.4-3.9-5.4-3.9-8.5s1.3-6.1 3.9-8.5z"/>'
    ),
    "terminal": (
        '<rect x="2.5" y="4" width="19" height="16" rx="2"/>'
        '<path d="M6.5 9.5L9.5 12l-3 2.5M11.5 15h6"/>'
    ),
    "folder": (
        '<path d="M3.5 6.6A1.6 1.6 0 0 1 5.1 5h4.2l2 2.4h7.6A1.6 1.6 0 0 1 20.5 9v9a1.6 1.6 0 0 1-1.6 1.6H5.1A1.6 1.6 0 0 1 3.5 18z"/>'
    ),
    "clock": '<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>',
    "copy": (
        '<rect x="8.5" y="8.5" width="11" height="11" rx="1.8"/>'
        '<path d="M15.5 8.5V5.6A1.6 1.6 0 0 0 13.9 4H5.6A1.6 1.6 0 0 0 4 5.6v8.3a1.6 1.6 0 0 0 1.6 1.6h2.9"/>'
    ),
    "plus": '<path d="M12 5v14M5 12h14"/>',
    "power": '<path d="M12 3.5v8"/><path d="M7 6.6a8 8 0 1 0 10 0"/>',
    "menu": '<path d="M4 7h16M4 12h16M4 17h16"/>',
    "grid": (
        '<rect x="3.5" y="3.5" width="17" height="17" rx="2"/>'
        '<path d="M9.7 3.5v17M14.3 3.5v17M3.5 9.7h17M3.5 14.3h17"/>'
    ),
    "link": (
        '<path d="M10 13.8a3.6 3.6 0 0 0 5.1 0l3-3a3.6 3.6 0 0 0-5.1-5.1l-1.4 1.4"/>'
        '<path d="M14 10.2a3.6 3.6 0 0 0-5.1 0l-3 3a3.6 3.6 0 0 0 5.1 5.1l1.4-1.4"/>'
    ),
}


def write_svgs() -> int:
    os.makedirs(ICON_DIR, exist_ok=True)
    for name, body in ICONS.items():
        path = os.path.join(ICON_DIR, name + ".svg")
        with open(path, "w", encoding="utf-8", newline="\n") as fh:
            fh.write(_HEAD + body + "</svg>\n")
    return len(ICONS)


# ---------------------------------------------------------------------------
# .ico file
# ---------------------------------------------------------------------------

def _draw_master(size: int = 1024):
    from PIL import Image, ImageDraw

    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    s = size / 1024.0

    def px(v: float) -> float:
        return v * s

    # Rounded tile with a vertical gradient (dark slate to deeper navy).
    top = (23, 37, 58, 255)
    bottom = (10, 18, 32, 255)
    mask = Image.new("L", (size, size), 0)
    ImageDraw.Draw(mask).rounded_rectangle(
        [px(32), px(32), px(992), px(992)], radius=px(196), fill=255
    )
    grad = Image.new("RGBA", (size, size))
    gd = ImageDraw.Draw(grad)
    for y in range(size):
        t = y / max(1, size - 1)
        gd.line(
            [(0, y), (size, y)],
            fill=(
                int(top[0] + (bottom[0] - top[0]) * t),
                int(top[1] + (bottom[1] - top[1]) * t),
                int(top[2] + (bottom[2] - top[2]) * t),
                255,
            ),
        )
    img.paste(grad, (0, 0), mask)

    accent = (45, 212, 191, 255)      # teal
    accent_dim = (20, 148, 137, 255)
    paper = (226, 240, 250, 255)

    # Display frame.
    d.rounded_rectangle(
        [px(196), px(236), px(828), px(660)],
        radius=px(44),
        outline=accent,
        width=int(px(34)),
    )
    # Stand.
    d.rounded_rectangle([px(460), px(660), px(564), px(748)], radius=px(16), fill=accent)
    d.rounded_rectangle([px(372), px(748), px(652), px(792)], radius=px(22), fill=accent)

    # Four panes: three dim, one highlighted (the remote session in focus).
    pane = [
        (px(258), px(298), px(468), px(424)),
        (px(508), px(298), px(766), px(424)),
        (px(258), px(468), px(468), px(598)),
        (px(508), px(468), px(766), px(598)),
    ]
    for i, box in enumerate(pane):
        if i == 3:
            d.rounded_rectangle(box, radius=px(16), fill=accent)
        else:
            d.rounded_rectangle(box, radius=px(16), fill=accent_dim)

    # Connection arc under the stand (the QEMU link to the guacd appliance).
    d.arc(
        [px(268), px(806), px(756), px(1016)],
        start=196,
        end=344,
        fill=paper,
        width=int(px(24)),
    )
    d.ellipse([px(254), px(886), px(302), px(934)], fill=paper)
    d.ellipse([px(722), px(886), px(770), px(934)], fill=paper)

    return img


def write_ico(path: str) -> None:
    from PIL import Image

    master = _draw_master(1024)
    sizes = [256, 128, 64, 48, 32, 24, 20, 16]
    frames = [master.resize((n, n), Image.LANCZOS) for n in sizes]
    frames[0].save(
        path,
        format="ICO",
        sizes=[(n, n) for n in sizes],
        append_images=frames[1:],
    )


def main() -> int:
    count = write_svgs()
    ico = os.path.join(ASSETS, "guacwin.ico")
    write_ico(ico)
    print("wrote %d SVG icons to %s" % (count, ICON_DIR))
    print("wrote %s (%d bytes)" % (ico, os.path.getsize(ico)))
    return 0


if __name__ == "__main__":
    sys.exit(main())
