#!/usr/bin/env python3
"""Generator for social-card.png, the og:image / twitter:image share card.

Renders the wordmark (IBM Plex Sans 700), the 1:3:1 active-slot rule matching
favicon.svg, and the tagline (IBM Plex Sans 400) from the real webfont outlines
in ./fonts/ibmplexsans.ttf, so the card matches the Ink & Paper site without
relying on system fonts being installed. The card is 1200x630 (the standard
summary_large_image size).

To change the wordmark or tagline: edit WORDMARK / TAGLINE below, then re-run:

    pip install fonttools                   # one-time, for the ttf outlines
    python3 social-card.py                  # writes social-card.svg
    rsvg-convert -w 1200 -h 630 social-card.svg -o social-card.png
    # or with ImageMagick 7:
    # magick -background none -density 144 social-card.svg -resize 1200x630 social-card.png

social-card.png is the served asset (registered in static.go); social-card.svg
is the intermediate source.
"""
import copy
import os
import re

from fontTools.pens.boundsPen import BoundsPen
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont

# ---- editable copy ------------------------------------------------------
WORDMARK = "ottrec.ca"          # a ".ca"/".com"/".org" tail is auto-muted
TAGLINE  = "Ottawa recreation schedules, in one place."
# -------------------------------------------------------------------------

HERE = os.path.dirname(os.path.abspath(__file__))
FONT = os.path.join(HERE, "fonts", "ibmplexsans.ttf")

# Ink & Paper light tokens (matching website.css & favicon.svg)
BG1 = "#F6F6F3"
BG2 = "#E7E7E0"
INK = "#121211"
MUTED = "#5C5C57"
ACCENT = "#0B5CAD"
FLANK = "#9EC2E8"


def round_path(d: str) -> str:
    return re.sub(
        r"-?\d+\.\d+",
        lambda m: str(round(float(m.group(0)), 2)).rstrip("0").rstrip("."),
        d,
    )


def load(wght: int):
    f = TTFont(FONT)
    inst = instantiateVariableFont(copy.deepcopy(f), {"wght": wght}, inplace=False)
    return inst.getGlyphSet(), inst.getBestCmap()


bold_gs, bold_cmap = load(700)
reg_gs, reg_cmap = load(400)


def bounds(gs, cmap, ch: str):
    bp = BoundsPen(gs)
    gs[cmap[ord(ch)]].draw(bp)
    return bp.bounds


def run(gs, cmap, text: str, s: float, x: float, baseline: float, fill: str, tracking: float = 0.0):
    out = []
    pen = x
    for i, ch in enumerate(text):
        g = gs[cmap[ord(ch)]]
        p = SVGPathPen(gs)
        g.draw(p)
        d = round_path(p.getCommands())
        if d:
            out.append(
                f'<g transform="translate({pen:.2f},{baseline:.2f}) scale({s},{-s})">'
                f'<path d="{d}" fill="{fill}"/></g>'
            )
        pen += g.width * s
        if i + 1 < len(text):
            pen += tracking * s
    return "".join(out), pen


def width(gs, cmap, text: str, s: float, tracking: float = 0.0) -> float:
    return sum(gs[cmap[ord(c)]].width * s for c in text) + tracking * s * max(0, len(text) - 1)


def build(wordmark: str, tagline: str) -> str:
    W, H = 1200, 630
    s, tracking, base = 0.195, -12.0, 304.0
    tail = next((t for t in (".ca", ".com", ".org") if wordmark.endswith(t)), "")
    head = wordmark[: len(wordmark) - len(tail)] if tail else wordmark

    x0 = (W - width(bold_gs, bold_cmap, wordmark, s, tracking)) / 2.0
    hp, xmid = run(bold_gs, bold_cmap, head, s, x0, base, INK, tracking)
    if tail:
        tp, xend = run(bold_gs, bold_cmap, tail, s, xmid + tracking * s, base, MUTED, tracking)
    else:
        tp, xend = "", xmid

    # Align the 1:3:1 active-slot bar (6.5 : 3 : 26 : 3 : 6.5) with the wordmark's visual edges
    first_b = bounds(bold_gs, bold_cmap, wordmark[0])
    last_b = bounds(bold_gs, bold_cmap, wordmark[-1])
    last_w = bold_gs[bold_cmap[ord(wordmark[-1])]].width
    bar_x0 = x0 + first_b[0] * s
    bar_x1 = xend - (last_w - last_b[2]) * s
    unit = (bar_x1 - bar_x0) / 45.0
    wf, gap, wm = 6.5 * unit, 3.0 * unit, 26.0 * unit
    bar_y, bar_h, bar_rx = base + 44.0, 18.0, 5.4

    bars = (
        f'<rect x="{bar_x0:.2f}" y="{bar_y:.2f}" width="{wf:.2f}" height="{bar_h:.2f}" rx="{bar_rx}" fill="{FLANK}"/>'
        f'<rect x="{bar_x0 + wf + gap:.2f}" y="{bar_y:.2f}" width="{wm:.2f}" height="{bar_h:.2f}" rx="{bar_rx}" fill="{ACCENT}"/>'
        f'<rect x="{bar_x0 + wf + gap + wm + gap:.2f}" y="{bar_y:.2f}" width="{wf:.2f}" height="{bar_h:.2f}" rx="{bar_rx}" fill="{FLANK}"/>'
    )

    ts = 0.040
    tg, _ = run(reg_gs, reg_cmap, tagline, ts, (W - width(reg_gs, reg_cmap, tagline, ts)) / 2.0, base + 146.0, MUTED)

    return (
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}">\n'
        "  <defs>\n"
        '    <linearGradient id="bg" x1="0" y1="0" x2="0.4" y2="1">\n'
        f'      <stop offset="0" stop-color="{BG1}"/>\n'
        f'      <stop offset="1" stop-color="{BG2}"/>\n'
        "    </linearGradient>\n"
        "  </defs>\n"
        f'  <rect width="{W}" height="{H}" fill="url(#bg)"/>\n'
        f"  {hp}{tp}\n"
        f"  {bars}\n"
        f"  {tg}\n"
        "</svg>\n"
    )


if __name__ == "__main__":
    out_svg = os.path.join(HERE, "social-card.svg")
    with open(out_svg, "w") as fp:
        fp.write(build(WORDMARK, TAGLINE))
    print("wrote social-card.svg — now run rsvg-convert (or magick) from this file's docstring")
