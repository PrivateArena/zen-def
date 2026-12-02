#!/usr/bin/env python3
"""Derive every icon artifact of a Gio app from one parametric description.

The mark is described once - the MARK tables, plus the layers function that reads
them - and everything else follows: the scalable SVG, the freedesktop hicolor theme
tree, the .ico, the .icns, and the rasters the binary embeds. Nothing else is ever
edited by hand.

    python3 build.py                    # svg, png, ico, icns, embed set
    python3 build.py --preview          # + a dark/light size contact sheet
    python3 build.py --only app         # one mark (a single-mark app)
    python3 build.py --out /tmp/icons   # write somewhere else (smoke test)

Requires rsvg-convert (librsvg2-bin); the rest is Python standard library. A
raster-derived mark (the cropping route) needs no extra dependency either: point a mark's "raster" key at a master PNG instead of describing paths.

Your mark goes in two places, and nowhere else: the tables between the MARK
markers, and the three functions under "layers" that turn those numbers into
[(fill, path, points)] triples. Everything else is machinery that has been run
against real panel sizes - fitting a mark to its own ink box, keeping tips exactly
on the curve, dropping stale sizes - and rewriting it buys nothing.
"""
import argparse
import base64
import glob
import math
import os
import shutil
import struct
import subprocess
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))

# --------------------------------------------------------------- application id
# Must equal the id the app publishes (gioui.org/app.ID, the desktop entry file
# name, StartupWMClass). Filenames carry it, so the panel can find the icon.
APP_ID = "zen-def"
APP_NAME = "Default Applications"   # what <title> and the accessibility label say

# --------------------------------------------------------------------- colours
# The two tones are the two halves of the mark: the pale page, and the indigo
# seal that owns a corner of it. The page's own edge is the only thing that keeps
# it off a light panel, so it is drawn as a filled frame rather than as a hairline
# that a 16 px render would drop.
PAPER = "#f5f6f8"       # the body of the document
EDGE = "#5a6472"        # its edge
INK = "#8b95a3"         # the three text lines
BADGE = "#3f51b5"       # the seal, and the colour the person is cut from
FIELD = "#ffffff"       # the white field inside the seal

# ========================================================================== MARK
# ==========  YOUR MARK: THE TABLES BETWEEN THESE MARKERS, PLUS "layers" BELOW  ===
# zen-def edits the association between a document and the application that opens
# it, so the mark is a page with a seal on its corner. The numbers are kept on the
# 48-unit grid the master was drawn on, because that is the grid the picture was
# fitted by eye on; `grid()` below is the only place they are turned into canvas
# units, and the canvas is 256 units on a side whatever size is being rendered.
DOC = {
    # The page's own rectangle, and the border drawn *around* it: a filled frame
    # with the paper inside, never a stroke. A 2-unit stroke is a third of a pixel
    # at 16 px, where it simply stops being drawn, and a stroke has no ink box of
    # its own for the fit to measure.
    "x0": 7, "y0": 4, "x1": 33, "y1": 38, "r": 3, "border": 2,
}
# The text lines, top first: (y, x start, x end). The last one is shorter because
# three equal lines read as a table, and this is a paragraph.
LINES = [(12, 12, 28), (18, 12, 28), (24, 12, 23)]
LINE_HW = 1                        # half width of a text line

# The seal: the one element with enough mass to survive a 16 px panel. It sits on
# the page's bottom-right corner, which is what says "an application is attached
# to this type" without a single word.
SEAL = {"cx": 32, "cy": 33, "r": 12}

# The person inside the seal. The master knocked this out of a white disc with
# opposite path winding; here it is three positive shapes instead, which is the
# same picture and needs no reader to check which way a subpath runs. The disc is
# the field, the head is a circle, and the shoulders are the band between two
# arcs: the outer one through `bottom`, the inner dome through `crown`.
PERSON = {
    "disc": {"cx": 32, "cy": 33, "r": 7.5},
    "head": {"cx": 32, "cy": 30.5, "r": 2.4},
    "band": {"left": (28.4, 35.9), "right": (35.6, 35.9),
             "crown": (32, 33.6), "bottom": (32, 37.7)},
}
# ======================================================================= END MARK

CANVAS = 256
# Transparent border around the ink bounding box, in canvas units. The mark is
# already fitted to its own box, so this is the only padding there is: 2 units is
# 0.125 px at 16 px, thinner than the antialiasing fringe, so the taskbar mark
# spends every pixel it can and keeps its own aspect ratio rather than padding.
MARGIN = 2                        # greedy crop: the panel, not the frame

# Every mark this app ships. zen-def has one face: the desktop entry resolves one
# icon name, and nothing inside the app draws a second copy of itself. "raster":
# "master.png" would swap the vector layers for a master PNG; the fit maths is the
# same either way.
MARKS = {
    "app": {
        "name": APP_ID,
        "theme": True,                       # desktop entry only resolves one icon
        "embed": [16, 24, 32, 48, 64, 128],  # what the window manager gets
        "margin": MARGIN,
        "raster": None,
    },
}

# Sizes rendered into hicolor/; the freedesktop theme asks for a fixed ladder.
SIZES = [16, 24, 32, 48, 64, 128, 256, 512, 1024]

# ----------------------------------------------------------------- vector maths
def P(p): return "%.2f,%.2f" % p

def poly(pts):
    return "M " + " L ".join(P(p) for p in pts) + " Z"

# Every round shape in the mark is SAMPLED into a polygon: a path with no samples
# has no points to report, and the points are the ink box the whole canvas is
# fitted to. At 1024 px the chord of a 96-segment circle is a quarter pixel.
def arc_pts(cx, cy, r, a0, a1, n=32):
    """Points on a circle from a0 to a1, in degrees, in the screen's own sense:
    0 is right, 90 is down. The sweep may be negative, or longer than a turn."""
    return [(cx + r * math.cos(math.radians(a0 + (a1 - a0) * i / n)),
             cy + r * math.sin(math.radians(a0 + (a1 - a0) * i / n)))
            for i in range(n + 1)]

def circle_pts(cx, cy, r, n=96):
    return arc_pts(cx, cy, r, -90, 270, n)

def roundrect_pts(x0, y0, x1, y1, r, n=16):
    """Boundary of an axis-aligned rounded rectangle, clockwise from the left end
    of the top edge; the straight edges are the joins between the corner arcs."""
    return (arc_pts(x0 + r, y0 + r, r, 180, 270, n) +
            arc_pts(x1 - r, y0 + r, r, 270, 360, n) +
            arc_pts(x1 - r, y1 - r, r, 0, 90, n) +
            arc_pts(x0 + r, y1 - r, r, 90, 180, n))

def capsule_pts(x0, x1, cy, hw, n=24):
    """A line with round ends: the filled shape a round-capped stroke leaves."""
    return arc_pts(x1, cy, hw, -90, 90, n) + arc_pts(x0, cy, hw, 90, 270, n)

def circumcircle(a, b, c):
    """Centre and radius of the circle through three points."""
    d = 2 * (a[0] * (b[1] - c[1]) + b[0] * (c[1] - a[1]) + c[0] * (a[1] - b[1]))
    if abs(d) < 1e-9:
        raise SystemExit("three collinear points describe no arc: %s %s %s" % (a, b, c))
    a2, b2, c2 = a[0] ** 2 + a[1] ** 2, b[0] ** 2 + b[1] ** 2, c[0] ** 2 + c[1] ** 2
    ux = (a2 * (b[1] - c[1]) + b2 * (c[1] - a[1]) + c2 * (a[1] - b[1])) / d
    uy = (a2 * (c[0] - b[0]) + b2 * (a[0] - c[0]) + c2 * (b[0] - a[0])) / d
    return ux, uy, math.hypot(a[0] - ux, a[1] - uy)

def arc_through(p, g, q, n=48):
    """Sampled arc from p to q. Three points fix a circle and `g` says which of its
    two arcs is meant, which is why the shoulders can be stored as four points
    instead of as a radius, a centre and two angles nobody can check by eye."""
    cx, cy, r = circumcircle(p, g, q)
    ang = lambda v: math.atan2(v[1] - cy, v[0] - cx)
    a0, sweep = ang(p), (ang(q) - ang(p)) % (2 * math.pi)
    if (ang(g) - a0) % (2 * math.pi) > sweep:      # g is on the other arc
        sweep -= 2 * math.pi
    return [(cx + r * math.cos(a0 + sweep * i / n), cy + r * math.sin(a0 + sweep * i / n))
            for i in range(n + 1)]

# ---------------------------------------------------------------------- layers
# The other half of a mark: read the tables above, return [(fill, path, points)] in
# painting order. The points are not decoration - they are the ink bounding box the
# whole canvas is fitted to, so a path that leaves them out ends up cropped by
# accident or padded by guesswork. Every sampler above returns its own samples for
# exactly that reason.

GRID = 48.0                       # the grid the master was drawn on

def grid(pts):
    """Points from the master's 48-unit grid to the 256-unit canvas."""
    k = CANVAS / GRID
    return [(x * k, y * k) for x, y in pts]

def disc_of(c):
    return grid(circle_pts(c["cx"], c["cy"], c["r"]))

def layers(mark):
    """Painting order: the page, its lines, then the seal over the page's corner,
    then the person put back in the seal's own colour."""
    d = DOC
    half = d["border"] / 2
    frame = grid(roundrect_pts(d["x0"] - half, d["y0"] - half,
                               d["x1"] + half, d["y1"] + half, d["r"] + half))
    paper = grid(roundrect_pts(d["x0"] + half, d["y0"] + half,
                               d["x1"] - half, d["y1"] - half, max(0.0, d["r"] - half)))
    ls = [(EDGE, poly(frame), frame), (PAPER, poly(paper), paper)]
    for y, x0, x1 in LINES:
        line = grid(capsule_pts(x0, x1, y, LINE_HW))
        ls.append((INK, poly(line), line))
    seal = disc_of(SEAL)
    ls.append((BADGE, poly(seal), seal))
    field = disc_of(PERSON["disc"])
    ls.append((FIELD, poly(field), field))
    band = PERSON["band"]
    shoulders = grid(arc_through(band["left"], band["bottom"], band["right"]) +
                     arc_through(band["right"], band["crown"], band["left"]))
    for pts in (disc_of(PERSON["head"]), shoulders):
        ls.append((BADGE, poly(pts), pts))
    return ls

# ---------------------------------------------------------------------- framing
def fit(box, margin):
    """Uniform scale and translation that centred a box into the canvas, less a
    transparent margin. Aspect ratio is never broken: whatever slack is left goes
    to the short axis, so the mark's own shape decides the empty space."""
    x0, y0, x1, y1 = box
    side = CANVAS - 2 * margin
    s = min(side / (x1 - x0), side / (y1 - y0))
    tx = margin + (side - (x1 - x0) * s) / 2 - x0 * s
    ty = margin + (side - (y1 - y0) * s) / 2 - y0 * s
    return s, tx, ty

def master_path(cfg):
    """A raster master is written next to this script unless the path is absolute,
    and it is always a PNG: it is the only raster this script can measure (its ink
    box comes from the alpha channel) and the only one the pipeline re-encodes."""
    p = cfg["raster"]
    if not p.lower().endswith(".png"):
        raise SystemExit('raster master must be a PNG (crop-mark.py writes one): %s' % p)
    return p if os.path.isabs(p) else os.path.join(HERE, p)

def svg_of(mark, size=CANVAS):
    cfg = MARKS[mark]
    if cfg["raster"]:
        src = master_path(cfg)
        w, h, _ = png_size(src)
        box = raster_ink(src)
        s, tx, ty = fit(box, cfg["margin"])
        b64 = base64.b64encode(open(src, "rb").read()).decode()
        inner = ('    <image x="0" y="0" width="%d" height="%d" '
                 'href="data:image/png;base64,%s"/>' % (w, h, b64))
    else:
        ls = layers(mark)
        pts = [p for _, _, pp in ls for p in pp]
        xs = [p[0] for p in pts]
        ys = [p[1] for p in pts]
        s, tx, ty = fit((min(xs), min(ys), max(xs), max(ys)), cfg["margin"])
        inner = "\n".join('    <path fill="%s" fill-rule="nonzero" d="%s"/>' % (fill, path)
                          for fill, path, _ in ls)
    return ('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" '
            'role="img" aria-label="%s">\n'
            '  <title>%s</title>\n'
            '  <g transform="translate(%.3f %.3f) scale(%.5f)">\n%s\n  </g>\n</svg>\n'
            % (CANVAS, CANVAS, size, size, APP_NAME, APP_NAME, tx, ty, s, inner))

def render(svg_path, png_path, size):
    subprocess.run(["rsvg-convert", "-w", str(size), "-h", str(size), svg_path, "-o", png_path],
                   check=True)

# ---------------------------------------------------------------- binary formats
def png_size(data_or_path):
    """Width, height and colour type of a PNG, from the header alone."""
    data = data_or_path if isinstance(data_or_path, bytes) else open(data_or_path, "rb").read()
    w, h, _depth, ctype = struct.unpack(">IIBB", data[16:26])
    return w, h, ctype

def png_pixels(data):
    """Decode an 8 bit non interlaced RGB/RGBA PNG (what rsvg-convert writes)."""
    pos, idat, w, h, ctype = 8, [], 0, 0, 6
    while pos + 8 <= len(data):
        ln = struct.unpack(">I", data[pos:pos + 4])[0]
        typ = data[pos + 4:pos + 8]
        body = data[pos + 8:pos + 8 + ln]
        pos += 12 + ln
        if typ == b"IHDR":
            w, h, depth, ctype = struct.unpack(">IIBB", body[:10])
            if depth != 8 or ctype not in (2, 6):
                raise SystemExit("unexpected PNG format (depth %d, colour %d)" % (depth, ctype))
        elif typ == b"IDAT":
            idat.append(body)
        elif typ == b"IEND":
            break
    raw = zlib.decompress(b"".join(idat))
    bpp = 4 if ctype == 6 else 3
    stride = w * bpp
    prev = bytearray(stride)
    rows = []
    for y in range(h):
        off = y * (stride + 1)
        ft = raw[off]
        line = bytearray(raw[off + 1:off + 1 + stride])
        for x in range(stride):
            a = line[x - bpp] if x >= bpp else 0
            bb = prev[x]
            c = prev[x - bpp] if x >= bpp else 0
            if ft == 1:
                line[x] = (line[x] + a) & 0xFF
            elif ft == 2:
                line[x] = (line[x] + bb) & 0xFF
            elif ft == 3:
                line[x] = (line[x] + ((a + bb) >> 1)) & 0xFF
            elif ft == 4:
                p = a + bb - c
                pa, pb, pc = abs(p - a), abs(p - bb), abs(p - c)
                pred = a if (pa <= pb and pa <= pc) else (bb if pb <= pc else c)
                line[x] = (line[x] + pred) & 0xFF
        rows.append(line)
        prev = line
    return w, h, bpp, rows

def raster_ink(path):
    """Ink bounding box of a master PNG, in pixels: (x0, y0, x1, y1). A raster
    pasted from artwork is never centred by eye; the alpha channel says where it
    is, and a transparent border is cropped rather than scaled."""
    data = open(path, "rb").read()
    if png_size(data)[2] != 6:
        raise SystemExit("%s: a raster master needs an alpha channel (RGBA PNG)" % path)
    w, h, _, rows = png_pixels(data)
    x0, y0, x1, y1 = w, h, -1, -1
    for y, line in enumerate(rows):
        a = bytes(line[3::4])
        if not a.strip(b"\x00"):
            continue
        lo = len(a) - len(a.lstrip(b"\x00"))
        hi = len(a.rstrip(b"\x00")) - 1
        x0, y0, x1, y1 = min(x0, lo), min(y0, y), max(x1, hi), max(y1, y)
    if x1 < 0:
        raise SystemExit("%s: nothing but transparency" % path)
    return x0, y0, x1 + 1, y1 + 1

def write_png(path, w, h, rgba):
    raw = b"".join(b"\x00" + bytes(rgba[y * w * 4:(y + 1) * w * 4]) for y in range(h))
    def chunk(typ, data):
        c = typ + data
        return struct.pack(">I", len(data)) + c + struct.pack(">I", zlib.crc32(c) & 0xFFFFFFFF)
    with open(path, "wb") as fh:
        fh.write(b"\x89PNG\r\n\x1a\n")
        fh.write(chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 6, 0, 0, 0)))
        fh.write(chunk(b"IDAT", zlib.compress(raw, 9)))
        fh.write(chunk(b"IEND", b""))

def upscale_nearest(src, dst, factor):
    """Pixel art blow-up, so the damage done by small sizes stays visible."""
    w, h, bpp, rows = png_pixels(open(src, "rb").read())
    big = bytearray(w * factor * h * factor * 4)
    for y in range(h * factor):
        line = rows[y // factor]
        for x in range(w * factor):
            o = (y * w * factor + x) * 4
            i = x // factor * bpp
            big[o:o + 4] = bytes(line[i:i + bpp]) if bpp == 4 else bytes((line[i], line[i + 1], line[i + 2], 255))
    write_png(dst, w * factor, h * factor, big)

def ico_bmp_entry(png_bytes):
    """32 bpp BGRA DIB: BITMAPINFOHEADER, bottom-up pixels, empty AND mask."""
    w, h, bpp, rows = png_pixels(png_bytes)
    px = bytearray()
    for line in reversed(rows):
        for x in range(w):
            i = x * bpp
            r, g, b = line[i], line[i + 1], line[i + 2]
            a = line[i + 3] if bpp == 4 else 255
            px += bytes((b, g, r, a))
    mask_row = (w + 31) // 32 * 4
    hdr = struct.pack("<IiiHHIIiiII", 40, w, h * 2, 1, 32, 0, len(px), 0, 0, 0, 0)
    return hdr + bytes(px) + bytes(mask_row * h)

def write_ico(pngs, path):
    """Every size in one .ico; 256 px stays a PNG payload, as Explorer expects."""
    entries = [(s, d if s >= 256 else ico_bmp_entry(d)) for s, d in sorted(pngs)]
    offset = 6 + 16 * len(entries)
    direntry, blobs = bytearray(), bytearray()
    for size, payload in entries:
        direntry += struct.pack("<BBBBHHII", size % 256, size % 256, 0, 0, 1, 32, len(payload), offset)
        offset += len(payload)
        blobs += payload
    with open(path, "wb") as fh:
        fh.write(struct.pack("<HHH", 0, 1, len(entries)) + bytes(direntry) + bytes(blobs))

ICNS_TYPES = {16: "icp4", 32: "icp5", 64: "ic12", 128: "ic07", 256: "ic08",
              512: "ic09", 1024: "ic14"}

# The ladders the two containers are expected to hold. A .ico without 256 px loses
# the large Explorer tile; an .icns without 512/1024 looks soft on a Retina Dock.
# Sizes with no ICNS chunk type (24, 48) go to the theme and the .ico only.
ICO_SIZES = [16, 24, 32, 48, 64, 128, 256]
ICNS_SIZES = [16, 32, 64, 128, 256, 512, 1024]

def write_icns(pngs, path):
    """ICNS of PNG payloads (Mac OS X 10.7 and later)."""
    chunks = b""
    for size, data in sorted(pngs):
        code = ICNS_TYPES.get(size)
        if code:
            chunks += code.encode() + struct.pack(">I", len(data) + 8) + data
    with open(path, "wb") as fh:
        fh.write(b"icns" + struct.pack(">I", len(chunks) + 8) + chunks)

# ----------------------------------------------------------------------- preview
def write_preview(svg, out_png, sizes=(16, 24, 32, 48, 64, 128), zoom=5):
    """Each size blown up pixel-perfect and shown at 1:1, on a dark and a light
    panel colour: the two things a taskbar can look like."""
    tiles = os.path.join(os.path.dirname(out_png) or ".", ".preview-tiles")
    os.makedirs(tiles, exist_ok=True)
    cells = []
    for s in sizes:
        small = os.path.join(tiles, "t%d.png" % s)
        render(svg, small, s)
        big = os.path.join(tiles, "z%d.png" % s)
        upscale_nearest(small, big, zoom)
        cells.append((s, os.path.abspath(big), os.path.abspath(small), max(s * zoom, 96)))

    pad = 16
    row_h = max(s * zoom for s, _, _, _ in cells) + 16 + 128
    width = pad + sum(c[3] + pad for c in cells)
    height = row_h * 2 + pad * 3
    body = []
    rows = [(pad, "#2b2f36"), (pad * 2 + row_h, "#e8eaee")]
    for y0, bg in rows:
        body.append('<rect x="0" y="%d" width="%d" height="%d" fill="%s"/>'
                    % (y0 - pad, width, row_h + pad, bg))
    x = pad
    for s, big, small, cw in cells:
        for y0, _ in rows:
            body.append('<image x="%.1f" y="%.1f" href="file://%s"/>' % (x + (cw - s * zoom) / 2, y0, big))
            body.append('<image x="%.1f" y="%.1f" href="file://%s"/>'
                        % (x + (cw - s) / 2, y0 + max(c[0] for c in cells) * zoom + 16, small))
        x += cw + pad
    sheet = ('<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" '
             'width="%d" height="%d" viewBox="0 0 %d %d">%s</svg>'
             % (width, height, width, height, "".join(body)))
    tmp = out_png + ".svg"
    with open(tmp, "w") as fh:
        fh.write(sheet)
    subprocess.run(["rsvg-convert", "-w", str(width), "-h", str(height), tmp, "-o", out_png], check=True)
    os.remove(tmp)
    shutil.rmtree(tiles, ignore_errors=True)

# ------------------------------------------------------------------------- emit
def sweep(mark, name, out):
    """Delete what this script previously wrote for a mark, so a change of size
    list or name cannot leave a stale file behind."""
    theme = os.path.join(out, "hicolor")
    sizes = [os.path.join(theme, d, "apps", name + ".png") for d in os.listdir(theme)] if os.path.isdir(theme) else []
    stale = [os.path.join(out, name + ext) for ext in (".svg", ".ico", ".icns")] \
        + sizes + [os.path.join(theme, "scalable", "apps", name + ".svg"),
                   os.path.join(out, "preview-%s.png" % mark)] \
        + glob.glob(os.path.join(out, "appicon", "%s-*.png" % mark))
    for path in stale:
        if os.path.isfile(path):
            os.remove(path)

def check(out, wanted):
    """Fail loudly if anything on disk disagrees with the tables above. The
    embedded set is compiled into a binary, so a stale raster is invisible."""
    want = {"%s-%d.png" % (m, s) for m in wanted for s in wanted[m]["embed"]}
    embed_dir = os.path.join(out, "appicon")
    if not os.path.isdir(embed_dir):
        raise SystemExit("icons: %s does not exist, so nothing was written" % embed_dir)
    every = {f for f in os.listdir(embed_dir) if f.endswith(".png")}
    have = {f for f in every if f.split("-")[0] in wanted}
    if have != want:
        missing, extra = sorted(want - have), sorted(have - want)
        raise SystemExit("icons: appicon/ disagrees with the embed table\n  missing %s\n  extra   %s"
                         % (", ".join(missing) or "-", ", ".join(extra) or "-"))
    # Rasters of a mark this run did not emit are not checked, so say so: the
    # binary embeds whatever is on disk, not what one run happened to write.
    strangers = sorted(f for f in every - have if f.split("-")[0] in MARKS)
    if strangers:
        print("note   %d raster(s) of marks not emitted in this run: %s"
              % (len(strangers), ", ".join(strangers[:6])))
    unknown = sorted(f for f in every - have if f.split("-")[0] not in MARKS)
    if unknown:
        raise SystemExit("icons: appicon/ holds files no mark owns: %s"
                         % ", ".join(unknown))
    for mark, cfg in wanted.items():
        if not cfg["theme"]:
            continue
        rasters = glob.glob(os.path.join(out, "hicolor", "*", "apps", cfg["name"] + ".png"))
        if rasters and {os.path.basename(p) for p in rasters} - {cfg["name"] + ".png"}:
            raise SystemExit("icons: hicolor/ holds a mark other than %s.png" % cfg["name"])
        scalable = os.path.join(out, "hicolor", "scalable", "apps", cfg["name"] + ".svg")
        if not os.path.isfile(scalable):
            raise SystemExit("icons: %s is missing" % scalable)
    print("check  %d embedded rasters match the table; theme tree and scalable svg present"
          % len(have))

def emit(mark, out, sizes):
    """Write <name>.svg plus, for the themed mark, the desktop theme tree and the
    executable containers. Every mark also gets the rasters the binary embeds."""
    cfg = MARKS[mark]
    name, theme = cfg["name"], cfg["theme"]
    if not os.path.isdir(os.path.join(out, "hicolor")):
        os.makedirs(os.path.join(out, "hicolor"))
    sweep(mark, name, out)

    svg_path = os.path.join(out, name + ".svg")
    with open(svg_path, "w") as fh:
        fh.write(svg_of(mark))
    print("svg    %s" % svg_path)

    if theme:
        for s in sizes:
            d = os.path.join(out, "hicolor", "%dx%d" % (s, s), "apps")
            os.makedirs(d, exist_ok=True)
            render(svg_path, os.path.join(d, name + ".png"), s)
        scalable = os.path.join(out, "hicolor", "scalable", "apps")
        os.makedirs(scalable, exist_ok=True)
        shutil.copyfile(svg_path, os.path.join(scalable, name + ".svg"))
        print("png    %d sizes in hicolor/ (+ scalable)" % len(sizes))
        # The containers want their own ladders. --sizes shrinks the *theme* tree;
        # letting it shrink these too would quietly cost Explorer its large tile and
        # the Dock its Retina chunk, which is a packaging bug, not a theme choice.
        pngs = []
        for s in sorted(set(ICO_SIZES) | set(ICNS_SIZES)):
            p = os.path.join(out, "hicolor", "%dx%d" % (s, s), "apps", name + ".png")
            if not os.path.isfile(p):
                p = os.path.join(out, ".%s-%d.png" % (name, s))   # container only
                render(svg_path, p, s)
            pngs.append((s, open(p, "rb").read()))
            if os.path.basename(p).startswith("."):
                os.remove(p)
        write_ico([e for e in pngs if e[0] <= 256], os.path.join(out, name + ".ico"))
        write_icns([e for e in pngs if e[0] in ICNS_TYPES], os.path.join(out, name + ".icns"))
        print("ico    %s\nicns   %s" % (os.path.join(out, name + ".ico"),
                                        os.path.join(out, name + ".icns")))

    embed_dir = os.path.join(out, "appicon")
    os.makedirs(embed_dir, exist_ok=True)
    for s in cfg["embed"]:
        render(svg_path, os.path.join(embed_dir, "%s-%d.png" % (mark, s)), s)
    print("embed  %s (%s)" % (embed_dir, ", ".join(str(s) for s in cfg["embed"])))

def main():
    ap = argparse.ArgumentParser(description=__doc__,
                                 formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--out", default=HERE, help="where to write the assets (default: this directory)")
    ap.add_argument("--sizes", default=",".join(str(s) for s in SIZES),
                    help="sizes to render into hicolor/ (the .ico and .icns keep their own ladders)")
    ap.add_argument("--only", action="append", help="emit one mark (repeatable); default: all")
    ap.add_argument("--preview", action="store_true", help="also write the contact sheets")
    args = ap.parse_args()
    sizes = [int(x) for x in args.sizes.split(",") if x]

    wanted = {m: c for m, c in MARKS.items() if not args.only or m in args.only}
    unknown = set(args.only or []) - set(MARKS)
    if unknown:
        raise SystemExit("unknown mark: %s (have %s)" % (", ".join(sorted(unknown)), ", ".join(MARKS)))

    for mark in wanted:
        emit(mark, args.out, sizes)
    check(args.out, wanted)

    if args.preview:
        for mark in wanted:
            out = os.path.join(args.out, "preview-%s.png" % mark)
            write_preview(os.path.join(args.out, MARKS[mark]["name"] + ".svg"), out)
            print("prev   %s" % out)

if __name__ == "__main__":
    main()
