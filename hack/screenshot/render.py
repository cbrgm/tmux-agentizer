"""Render a `tmux capture-pane -e -p` dump to a PNG. One-off helper for the README screenshot."""
import re
import sys
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

SRC, OUT, COLS = sys.argv[1], sys.argv[2], int(sys.argv[3])
SIZE, PAD, RADIUS = 26, 30, 18
BG, FG = (30, 30, 46), (205, 214, 244)
BASE16 = [
    (69, 71, 90), (243, 139, 168), (166, 227, 161), (249, 226, 175),
    (137, 180, 250), (245, 194, 231), (148, 226, 213), (186, 194, 222),
    (108, 112, 134), (243, 139, 168), (166, 227, 161), (249, 226, 175),
    (137, 180, 250), (245, 194, 231), (148, 226, 213), (205, 214, 244),
]

home = Path.home()
FONTS = {
    False: [home / "Library/Fonts/FiraMonoNerdFontMono-Regular.otf", "/System/Library/Fonts/Menlo.ttc",
            "/System/Library/Fonts/Apple Braille.ttf", "/System/Library/Fonts/Apple Symbols.ttf"],
    True: [home / "Library/Fonts/FiraMonoNerdFontMono-Bold.otf", "/System/Library/Fonts/Menlo.ttc",
           "/System/Library/Fonts/Apple Braille.ttf", "/System/Library/Fonts/Apple Symbols.ttf"],
}
fonts = {bold: [ImageFont.truetype(str(p), SIZE) for p in paths] for bold, paths in FONTS.items()}
primary = fonts[False][0]
ascent, descent = primary.getmetrics()
CW, CH = round(primary.getlength("M")), ascent + descent + 4


def has_glyph(font, ch, _cache={}):
    key = (id(font), ch)
    if key not in _cache:
        _cache[key] = bytes(font.getmask(ch)) != bytes(font.getmask("\U0010fffe")) or ch == " "
    return _cache[key]


def pick(ch, bold):
    for f in fonts[bold]:
        if has_glyph(f, ch):
            return f
    return fonts[bold][0]


def xterm(n):
    if n < 16:
        return BASE16[n]
    if n < 232:
        n -= 16
        return tuple(0 if v == 0 else 55 + 40 * v for v in (n // 36, n // 6 % 6, n % 6))
    g = 8 + 10 * (n - 232)
    return (g, g, g)


def parse(line):
    cells, fg, bg, bold, dim, rev = [], None, None, False, False, False
    pos = 0
    for m in re.finditer(r"\x1b\[([0-9;]*)m", line):
        for ch in line[pos:m.start()]:
            cells.append((ch, fg, bg, bold, dim, rev))
        pos = m.end()
        p = [int(x) if x else 0 for x in m.group(1).split(";")]
        i = 0
        while i < len(p):
            c = p[i]
            if c == 0:
                fg, bg, bold, dim, rev = None, None, False, False, False
            elif c == 1:
                bold = True
            elif c == 2:
                dim = True
            elif c == 7:
                rev = True
            elif c == 22:
                bold = dim = False
            elif c == 27:
                rev = False
            elif 30 <= c <= 37:
                fg = BASE16[c - 30]
            elif 90 <= c <= 97:
                fg = BASE16[c - 82]
            elif c == 39:
                fg = None
            elif 40 <= c <= 47:
                bg = BASE16[c - 40]
            elif c == 49:
                bg = None
            elif c in (38, 48) and i + 2 < len(p) and p[i + 1] == 5:
                col = xterm(p[i + 2])
                fg, bg = (col, bg) if c == 38 else (fg, col)
                i += 2
            elif c in (38, 48) and i + 4 < len(p) and p[i + 1] == 2:
                col = tuple(p[i + 2:i + 5])
                fg, bg = (col, bg) if c == 38 else (fg, col)
                i += 4
            i += 1
    for ch in line[pos:]:
        cells.append((ch, fg, bg, bold, dim, rev))
    return cells


# Box-drawing characters are drawn as lines so the frames join without gaps.
BOX = {"─": "lr", "│": "ud", "╭": "rd", "╮": "ld", "╰": "ru", "╯": "lu", "├": "udr", "└": "ur", "┤": "udl"}


def box(draw, x, y, arms, color):
    cx, cy, w = x + CW // 2, y + CH // 2, 3
    ends = {"l": (x, cy), "r": (x + CW, cy), "u": (cx, y), "d": (cx, y + CH)}
    for arm in arms:
        draw.line([(cx, cy), ends[arm]], fill=color, width=w)


rows = [parse(line) for line in Path(SRC).read_text().split("\n")]
while rows and not rows[-1]:
    rows.pop()
width, height = COLS * CW + 2 * PAD, len(rows) * CH + 2 * PAD
img = Image.new("RGBA", (width, height), (0, 0, 0, 0))
draw = ImageDraw.Draw(img)
draw.rounded_rectangle([0, 0, width - 1, height - 1], radius=RADIUS, fill=BG)

for r, cells in enumerate(rows):
    y = PAD + r * CH
    for c, (ch, fg, bg, bold, dim, rev) in enumerate(cells[:COLS]):
        x = PAD + c * CW
        fg, bg = fg or FG, bg or BG
        if rev:
            fg, bg = bg, fg
        if dim:
            fg = tuple((a + b) // 2 for a, b in zip(fg, BG))
        if bg != BG:
            draw.rectangle([x, y, x + CW, y + CH], fill=bg)
        if ch == " ":
            continue
        if ch in BOX:
            box(draw, x, y, BOX[ch], fg)
            continue
        draw.text((x, y + 2 + ascent), ch, font=pick(ch, bold), fill=fg, anchor="ls")

img.save(OUT)
print(OUT, img.size)
