#!/usr/bin/env python3
"""FarmExc promo video renderer.

Reads timeline.json (+ data-slides/*.json, flow/flow.json), takes whatever media
exists in scenes/ and audio/, draws everything else (data charts, the FarmExc
flow, captions, sources, placeholders for missing footage) and writes an MP4.

Usage (from promo-video/):
    ./render.sh                 # Hebrew, full video -> output/farmexc-promo-he.mp4
    ./render.sh --lang en       # English version
    ./render.sh --lang all      # both
    ./render.sh --stills        # one PNG per scene (quick visual check)
    ./render.sh --only s07_flow # render one scene only (fast iteration)
    ./render.sh --check         # validate layout + list missing media, no video
    ./render.sh --script        # regenerate SCRIPT.md from timeline.json

Every text block is fitted to a fixed box (font shrinks, then wraps); if it still
does not fit, or two boxes overlap, or a box leaves the title-safe area, the
render stops with a clear error instead of producing a broken frame.
"""
from __future__ import annotations

import argparse
import json
import math
import shutil
import subprocess
import sys
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont, features

ROOT = Path(__file__).resolve().parent.parent
FONT_PATH = ROOT / "assets" / "fonts" / "Heebo-Variable.ttf"
VIDEO_EXT = (".mp4", ".mov", ".m4v", ".webm", ".mkv")
IMAGE_EXT = (".jpg", ".jpeg", ".png", ".webp")
AUDIO_EXT = (".wav", ".mp3", ".m4a", ".aac", ".ogg", ".flac")

COL = {
    "bg": (11, 26, 19),
    "bg2": (22, 48, 35),
    "text": (246, 243, 236),
    "muted": (176, 192, 182),
    "accent": (126, 202, 120),
    "warn": (236, 166, 64),
    "track": (40, 66, 52),
    "shadow": (0, 0, 0),
}


class LayoutError(Exception):
    pass


# ---------------------------------------------------------------- utilities

def ease(x: float) -> float:
    x = max(0.0, min(1.0, x))
    return 1 - (1 - x) ** 3


def ramp(t: float, start: float, dur: float = 0.5) -> float:
    return ease((t - start) / dur) if dur > 0 else float(t >= start)


_fonts: dict = {}


def font(size: int, weight: str = "Regular") -> ImageFont.FreeTypeFont:
    key = (size, weight)
    if key not in _fonts:
        f = ImageFont.truetype(str(FONT_PATH), size, layout_engine=ImageFont.Layout.RAQM)
        f.set_variation_by_name(weight)
        _fonts[key] = f
    return _fonts[key]


def find_file(stem: str, exts) -> Path | None:
    base = ROOT / stem
    for ext in exts:
        p = base.with_suffix(ext)
        if p.exists():
            return p
    return None


def load_json(rel: str) -> dict:
    return json.loads((ROOT / rel).read_text(encoding="utf-8"))


def tr(obj, lang):
    """Pick the language variant of a {he:..., en:...} field."""
    if isinstance(obj, dict):
        return obj.get(lang) or obj.get("en") or ""
    return obj or ""


class Layer:
    """An RGBA sprite placed at (x, y), drawn with a variable opacity/offset."""

    def __init__(self, img: Image.Image, x: int, y: int):
        self.img, self.x, self.y = img, x, y
        self._alpha = img.getchannel("A")

    def draw(self, frame: Image.Image, alpha: float = 1.0, dy: int = 0, dx: int = 0):
        if alpha <= 0.01:
            return
        if alpha >= 0.99:
            frame.alpha_composite(self.img, (self.x + dx, self.y + dy))
            return
        img = self.img.copy()
        img.putalpha(self._alpha.point(lambda v: int(v * alpha)))
        frame.alpha_composite(img, (self.x + dx, self.y + dy))


# ---------------------------------------------------------------- text fitting

class Text:
    def __init__(self, ctx: "Ctx"):
        self.ctx = ctx

    def wrap(self, text: str, f, maxw: int) -> list[str]:
        d = self.ctx.direction
        lines, cur = [], ""
        for word in text.split():
            cand = f"{cur} {word}".strip()
            if f.getlength(cand, direction=d) <= maxw or not cur:
                cur = cand
            else:
                lines.append(cur)
                cur = word
        if cur:
            lines.append(cur)
        return lines

    def block(self, name, text, box, size, min_size=None, weight="Regular", max_lines=2,
              align="start", valign="top", fill=COL["text"], line_gap=1.22, pill=None,
              direction=None, register=True) -> Layer:
        """Fit `text` into box=(x, y, w, h) and return it as a Layer.

        Font size steps down from `size` to `min_size`; raises LayoutError if the
        text cannot fit in `max_lines` lines inside the box at `min_size`."""
        x, y, w, h = box
        if register:
            self.ctx.register(name, box)
        d = direction or self.ctx.direction
        min_size = min_size or max(14, int(size * 0.6))
        pad = pill or 0
        for s in range(size, min_size - 1, -2):
            f = font(s, weight)
            lines = self.wrap(text, f, w - 2 * pad) if d == self.ctx.direction else [text]
            lh = int(s * line_gap)
            if len(lines) <= max_lines and lh * len(lines) <= h and all(
                    f.getlength(ln, direction=d) <= w - 2 * pad for ln in lines):
                break
        else:
            raise LayoutError(
                f"[{self.ctx.scene_id}] '{name}' does not fit {w}x{h} at {min_size}px "
                f"in {max_lines} line(s): {text!r}")
        img = Image.new("RGBA", (w, h), (0, 0, 0, 0))
        dr = ImageDraw.Draw(img)
        total = lh * len(lines)
        top = {"top": 0, "center": (h - total) // 2, "bottom": h - total}[valign]
        if align == "start":
            align = "right" if d == "rtl" else "left"
        elif align == "end":
            align = "left" if d == "rtl" else "right"
        for i, ln in enumerate(lines):
            cy = top + lh * i + lh // 2
            lw = int(f.getlength(ln, direction=d))
            if align == "right":
                ax, anchor = w - pad, "rm"
            elif align == "left":
                ax, anchor = pad, "lm"
            else:
                ax, anchor = w // 2, "mm"
            if pill:
                l0 = {"right": w - pad - lw, "left": pad, "center": (w - lw) // 2}[align]
                dr.rounded_rectangle((l0 - pad, cy - lh // 2, l0 + lw + pad, cy + lh // 2),
                                     radius=lh // 4, fill=(0, 0, 0, 165))
            # soft shadow for legibility over footage
            if s >= 34:
                off = max(2, s // 30)
                dr.text((ax + off, cy + off), ln, font=f, fill=(0, 0, 0, 140), anchor=anchor, direction=d)
            dr.text((ax, cy), ln, font=f, fill=fill, anchor=anchor, direction=d)
            bb = dr.textbbox((ax, cy), ln, font=f, anchor=anchor, direction=d)
            if bb[0] < -2 or bb[2] > w + 2 or bb[1] < -4 or bb[3] > h + 4:
                raise LayoutError(f"[{self.ctx.scene_id}] '{name}' glyphs overflow box {box}: {bb}")
        return Layer(img, x, y)


def split_chunks(text: str, limit: int) -> list[str]:
    """Split narration into short subtitle chunks at punctuation, each <= limit chars."""
    phrases, cur = [], []
    for w in text.split():
        cur.append(w)
        if w[-1] in ".,:;!?":
            phrases.append(" ".join(cur))
            cur = []
    if cur:
        phrases.append(" ".join(cur))
    out = []
    for ph in phrases:
        if len(ph) > limit:  # split a long phrase into balanced halves at a word boundary
            ws = ph.split()
            best = min(range(1, len(ws)), key=lambda k: abs(len(" ".join(ws[:k])) - len(ph) / 2))
            out += [" ".join(ws[:best]), " ".join(ws[best:])]
        else:
            out.append(ph)
    merged = []
    for ph in out:
        if merged and len(merged[-1]) + 1 + len(ph) <= limit and merged[-1][-1] not in ".!?":
            merged[-1] += " " + ph
        else:
            merged.append(ph)
    return merged


class SubTrack:
    """Narration subtitles shown one short chunk at a time, timed to the spoken words."""
    BOX_Y, BOX_H = 940, 76

    def __init__(self, ctx, text):
        sc, W = ctx.scene, ctx.W
        self.chunks = split_chunks(text, 48 if ctx.rtl else 56)
        box = (int(W * 0.08), self.BOX_Y, int(W * 0.84), self.BOX_H)
        ctx.register("subtitle", box)
        self.layers = [ctx.text.block("subtitle", c, box, 42, 30, "Medium", 1, align="center",
                                      valign="center", pill=14, register=False) for c in self.chunks]
        off = sc.get("vo_offset", 0.3)
        words = sc.get("vo_words", {}).get(ctx.lang) or []
        vo_len = sc.get("vo_lens", {}).get(ctx.lang) or max(0.1, sc["duration"] - off - 0.4)
        n_disp = sum(len(c.split()) for c in self.chunks)
        starts, acc, chars, tot = [], 0, 0, sum(len(c) for c in self.chunks)
        for c in self.chunks:
            if words:
                idx = min(len(words) - 1, round(acc * len(words) / n_disp))
                starts.append(off + words[idx][0])
            else:
                starts.append(off + vo_len * chars / tot)
            acc += len(c.split())
            chars += len(c)
        starts[0] = min(starts[0], off)
        self.starts = starts

    def draw(self, f, t):
        k = -1
        for j, st in enumerate(self.starts):
            if t >= st - 0.05:
                k = j
        if k < 0:
            return
        self.layers[k].draw(f, ramp(t, self.starts[k] - 0.05, 0.12))


class Ctx:
    def __init__(self, cfg, lang, scene_id, subs=True, scene=None):
        self.W, self.H, self.fps = cfg["width"], cfg["height"], cfg["fps"]
        self.lang = lang
        self.direction = "rtl" if lang == "he" else "ltr"
        self.rtl = lang == "he"
        self.scene_id = scene_id
        self.scene = scene or {}
        self.subs = subs
        self.mx, self.my = int(self.W * 0.05), int(self.H * 0.06)  # title-safe margins
        self.boxes: list[tuple[str, tuple]] = []
        self.text = Text(self)

    def register(self, name, box):
        x, y, w, h = box
        if x < self.mx - 1 or y < self.my - 1 or x + w > self.W - self.mx + 1 or y + h > self.H - self.my + 1:
            raise LayoutError(f"[{self.scene_id}] '{name}' box {box} leaves the title-safe area")
        for other, ob in self.boxes:
            ox, oy, ow, oh = ob
            if x < ox + ow and ox < x + w and y < oy + oh and oy < y + h:
                raise LayoutError(f"[{self.scene_id}] '{name}' {box} overlaps '{other}' {ob}")
        self.boxes.append((name, box))

    def sx(self, x, w=0):
        """Mirror an x position for right-to-left layouts."""
        return self.W - x - w if self.rtl else x

    # shared bands -------------------------------------------------------
    def subtitle(self, text):
        if not self.subs or not text:
            return None
        return SubTrack(self, text)

    def source(self, text, name="source"):
        if not text:
            return None
        return self.text.block(name, text, (self.mx, 836, self.W - 2 * self.mx, 52), 29, 20,
                               "Regular", 1, align="start", valign="center", fill=COL["muted"])

    def watermark(self):
        box = (self.W - self.mx - 220, self.my, 220, 44) if not self.rtl else (self.mx, self.my, 220, 44)
        return self.text.block("watermark", "FarmExc", box, 34, 24, "Bold", 1,
                               align="end", valign="center", fill=COL["text"], direction="ltr")


# ---------------------------------------------------------------- backgrounds

def gradient(W, H, top, bottom) -> Image.Image:
    col = Image.new("RGB", (1, 256))
    for i in range(256):
        a = i / 255
        col.putpixel((0, i), tuple(int(top[k] * (1 - a) + bottom[k] * a) for k in range(3)))
    return col.resize((W, H), Image.BILINEAR)


def data_background(W, H) -> Image.Image:
    img = gradient(W, H, COL["bg2"], COL["bg"]).convert("RGBA")
    grid = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    d = ImageDraw.Draw(grid)
    for x in range(0, W, 96):
        d.line([(x, 0), (x, H)], fill=(255, 255, 255, 10))
    for y in range(0, H, 96):
        d.line([(0, y), (W, y)], fill=(255, 255, 255, 10))
    img.alpha_composite(grid)
    return img


def placeholder_art(W, H, tone) -> Image.Image:
    """Stylised stand-in drawn when real footage is missing."""
    S = 1.15  # oversize for slow zoom
    w, h = int(W * S), int(H * S)
    if tone == "buyer":
        img = gradient(w, h, (54, 62, 70), (24, 28, 32))
        d = ImageDraw.Draw(img)
        d.rectangle((0, int(h * .72), w, h), fill=(46, 46, 44))
        for i in range(6):  # pallets with crates
            x0 = int(w * (.08 + i * .15))
            for j in range(3):
                y1 = int(h * .72) - j * int(h * .09)
                d.rectangle((x0, y1 - int(h * .085), x0 + int(w * .11), y1 - 4),
                            fill=(160 + j * 10, 112, 60), outline=(90, 60, 30), width=3)
            d.rectangle((x0 - 6, int(h * .72), x0 + int(w * .11) + 6, int(h * .74)), fill=(120, 96, 64))
        d.rectangle((int(w * .7), int(h * .18), int(w * .98), int(h * .5)), fill=(30, 90, 120))
        for k in range(8):
            xx = int(w * .7) + k * int(w * .035)
            d.line((xx, int(h * .18), xx, int(h * .5)), fill=(20, 70, 96), width=6)
        return img
    dump = tone == "dump"
    sky = ((92, 70, 60), (190, 140, 96)) if dump else ((250, 196, 120), (255, 232, 190))
    img = gradient(w, h, *sky)
    d = ImageDraw.Draw(img)
    hz = int(h * .45)
    d.ellipse((int(w * .68), hz - 150, int(w * .68) + 170, hz + 20), fill=(255, 220, 150) if not dump else (210, 150, 100))
    field = (88, 98, 50) if dump else (74, 128, 58)
    d.rectangle((0, hz, w, h), fill=field)
    vx = w // 2
    for k in range(-14, 15):
        d.line((vx + k * 24, hz, vx + k * 260, h), fill=tuple(max(0, c - 28) for c in field), width=10)
    if dump:  # a pile of discarded produce
        import random
        rnd = random.Random(7)
        for _ in range(260):
            r = rnd.randint(16, 34)
            px = int(w * .5 + rnd.gauss(0, w * .12))
            py = int(h * .86 - abs(rnd.gauss(0, h * .07)))
            c = rnd.choice([(196, 60, 40), (210, 90, 46), (150, 120, 60), (120, 40, 30)])
            d.ellipse((px - r, py - r, px + r, py + r), fill=c, outline=(60, 30, 20), width=2)
    return img


class Background:
    """Frame source: real video, still image (slow zoom) or placeholder art."""

    def __init__(self, ctx, stem, tone, nframes, start=0.0, dim=0.0, kb=None):
        self.ctx, self.n, self.dim = ctx, nframes, dim
        kb = kb or {}
        self.z0, self.z1 = kb.get("zoom", [1.0, 1.08])
        self.c0, self.c1 = kb.get("center", [[0.5, 0.5], [0.5, 0.5]])
        self.proc = None
        self.path = find_file(stem, VIDEO_EXT + IMAGE_EXT) if stem else None
        self.missing = stem is not None and self.path is None
        W, H = ctx.W, ctx.H
        if self.path and self.path.suffix.lower() in VIDEO_EXT:
            vf = (f"scale={W}:{H}:force_original_aspect_ratio=increase,crop={W}:{H},"
                  f"fps={ctx.fps},format=rgb24")
            self.proc = subprocess.Popen(
                ["ffmpeg", "-v", "error", "-stream_loop", "-1", "-ss", str(start), "-i", str(self.path),
                 "-an", "-vf", vf, "-frames:v", str(nframes + 2 * ctx.fps), "-f", "rawvideo", "-"],
                stdout=subprocess.PIPE)
            self.still = None
        else:
            if self.path:
                src = Image.open(self.path).convert("RGB")
                S = 1.15
                scale = max(W * S / src.width, H * S / src.height)
                src = src.resize((int(src.width * scale), int(src.height * scale)), Image.LANCZOS)
            else:
                src = placeholder_art(W, H, tone or "field")
            self.still = src
        self.last = None

    def frame(self, i) -> Image.Image:
        W, H = self.ctx.W, self.ctx.H
        if self.proc:
            buf = self.proc.stdout.read(W * H * 3)
            if len(buf) == W * H * 3:
                self.last = Image.frombytes("RGB", (W, H), buf)
            img = self.last or Image.new("RGB", (W, H))
        else:
            # Ken Burns: eased zoom + pan between kb start/end (zoom 1.0 = whole oversized still)
            k = min(1.0, max(0.0, i / max(1, self.n - 1)))
            k = k * k * (3 - 2 * k)
            z = self.z0 + (self.z1 - self.z0) * k
            sw, sh = self.still.size
            cw, ch = W * 1.15 / z, H * 1.15 / z
            fx = self.c0[0] + (self.c1[0] - self.c0[0]) * k
            fy = self.c0[1] + (self.c1[1] - self.c0[1]) * k
            cx = min(max(fx * sw, cw / 2), sw - cw / 2)
            cy = min(max(fy * sh, ch / 2), sh - ch / 2)
            img = self.still.resize((W, H), Image.BILINEAR, box=(cx - cw / 2, cy - ch / 2, cx + cw / 2, cy + ch / 2))
        img = img.convert("RGBA")
        if self.dim:
            img.alpha_composite(Image.new("RGBA", (W, H), (0, 0, 0, int(255 * self.dim))))
        return img

    def close(self):
        if self.proc:
            self.proc.stdout.close()
            self.proc.wait()


def bottom_shade(W, H) -> Image.Image:
    g = Image.new("L", (1, 256))
    for i in range(256):
        g.putpixel((0, i), int(220 * max(0, (i - 90) / 166) ** 1.4))
    a = g.resize((W, H), Image.BILINEAR)
    img = Image.new("RGBA", (W, H), (0, 0, 0, 0))
    img.putalpha(a)
    return img


def missing_badge(ctx, stem):
    label = ("חסר וידאו: " if ctx.rtl else "Missing footage: ") + f"{stem}.mp4 / .jpg"
    box = (ctx.mx, ctx.my, 900, 48) if not ctx.rtl else (ctx.W - ctx.mx - 900, ctx.my, 900, 48)
    return ctx.text.block("missing-badge", label, box, 26, 18, "Bold", 1, align="start",
                          valign="center", fill=(30, 20, 0), line_gap=1.3), box


def inspection_card(ctx, spec):
    """Buyer intake card: role line + checklist ticking in, so the scene reads as a buyer's QC."""
    L = ctx.lang
    w, h = 640, 300
    x = ctx.sx(ctx.W - ctx.mx - w, w)
    y = ctx.my + 64
    ctx.register("inspection-card", (x, y, w, h))
    bg = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    ImageDraw.Draw(bg).rounded_rectangle((0, 0, w - 1, h - 1), radius=22, fill=(10, 22, 16, 215),
                                         outline=COL["accent"] + (255,), width=3)
    panel = Layer(bg, x, y)
    pad = 28
    role = ctx.text.block("insp-role", tr(spec["role"], L), (x + pad, y + 18, w - 2 * pad, 56), 34, 24, "Bold", 1,
                          align="start", valign="center", fill=COL["accent"], register=False)
    rows = []
    for j, c in enumerate(spec["checks"]):
        ry = y + 92 + j * 66
        tx = x + pad + 64 if not ctx.rtl else x + pad
        rows.append((ry, ctx.text.block(f"insp-{j}", tr(c, L), (tx, ry, w - 2 * pad - 64, 56), 36, 24, "Medium", 1,
                                        align="start", valign="center", register=False)))

    def draw(f, t):
        a = ramp(t, 0.3, 0.5)
        panel.draw(f, a * 0.95)
        role.draw(f, a)
        d = ImageDraw.Draw(f)
        for j, (ry, lay) in enumerate(rows):
            on = ramp(t, 1.0 + 0.7 * j, 0.35)
            if on <= 0:
                continue
            cx = (x + pad + 24) if not ctx.rtl else (x + w - pad - 24)
            cy = ry + 28
            col = COL["accent"] + (int(255 * on),)
            d.ellipse((cx - 22, cy - 22, cx + 22, cy + 22), fill=col)
            d.line((cx - 10, cy + 1, cx - 3, cy + 9, cx + 11, cy - 8), fill=COL["bg"] + (int(255 * on),), width=5)
            lay.draw(f, on)
    return draw


# ---------------------------------------------------------------- scene builders
# Each builder returns (render(i) -> RGB Image, close(), missing: list[str])

def build_media(ctx, sc, n):
    bg = Background(ctx, sc.get("media"), sc.get("placeholder_tone"), n, sc.get("media_start", 0), kb=sc.get("kb"))
    shade = bottom_shade(ctx.W, ctx.H)
    head = ctx.text.block("headline", tr(sc["headline"], ctx.lang),
                          (ctx.mx, 640, ctx.W - 2 * ctx.mx, 200), 150, 80, "Black", 1,
                          align="start", valign="bottom")
    sub = ctx.subtitle(tr(sc.get("vo"), ctx.lang))
    wm = ctx.watermark()
    badge = None
    if bg.missing:
        layer, box = missing_badge(ctx, sc["media"])
        pill = Image.new("RGBA", (layer.img.width, layer.img.height), (0, 0, 0, 0))
        tw = layer.img.getbbox() or (0, 0, layer.img.width, layer.img.height)
        ImageDraw.Draw(pill).rounded_rectangle((max(0, tw[0] - 16), 0, min(pill.width, tw[2] + 16), pill.height - 1),
                                               radius=14, fill=COL["warn"] + (235,))
        pill.alpha_composite(layer.img)
        badge = Layer(pill, layer.x, layer.y)
    card = inspection_card(ctx, sc["inspection"]) if sc.get("inspection") else None
    fps = ctx.fps

    def render(i):
        t = i / fps
        f = bg.frame(i)
        f.alpha_composite(shade)
        if card:
            card(f, t)
        a = ramp(t, 0.35, 0.6)
        head.draw(f, a, dy=int((1 - a) * 40))
        if sub:
            sub.draw(f, t)
        wm.draw(f, 0.85)
        if badge:
            badge.draw(f)
        return f

    return render, bg.close, ([sc["media"]] if bg.missing else [])


def build_bigstat(ctx, sc, n):
    data = load_json(sc["data"])
    L = ctx.lang
    base = data_background(ctx.W, ctx.H)
    W = ctx.W
    cw = W - 2 * ctx.mx
    num_box = (ctx.mx, 150, cw, 300)
    ctx.register("number", num_box)
    unit = ctx.text.block("unit", tr(data["unit"], L), (ctx.mx, 456, cw, 92), 72, 44, "Bold", 1,
                          align="center", valign="center", fill=COL["accent"])
    label = ctx.text.block("label", tr(data["label"], L), (ctx.mx + 120, 560, cw - 240, 132), 48, 32,
                           "Medium", 2, align="center", valign="top")
    sec = ctx.text.block("secondary", tr(data.get("secondary"), L), (ctx.mx + 120, 704, cw - 240, 110), 38,
                         26, "Regular", 2, align="center", valign="top", fill=COL["muted"]) if data.get("secondary") else None
    src = ctx.source(tr(data["source"], L))
    sub = ctx.subtitle(tr(sc.get("vo"), L))
    wm = ctx.watermark()
    value, dec = data["value"], data.get("decimals", 0)
    nf = font(280, "Black")
    # make sure the final number fits the box at this size
    final = f"{value:,.{dec}f}"
    if nf.getlength(final) > cw or 280 * 1.0 > num_box[3]:
        raise LayoutError(f"[{ctx.scene_id}] number {final} too wide")
    fps = ctx.fps

    def render(i):
        t = i / fps
        f = base.copy()
        k = ramp(t, 0.3, 1.6)
        txt = f"{value * k:,.{dec}f}"
        layer = Image.new("RGBA", (num_box[2], num_box[3]), (0, 0, 0, 0))
        ImageDraw.Draw(layer).text((num_box[2] // 2, num_box[3] // 2), txt, font=nf,
                                   fill=COL["text"] + (int(255 * max(0.0, min(1, t / .4))),), anchor="mm")
        f.alpha_composite(layer, (num_box[0], num_box[1]))
        unit.draw(f, ramp(t, 0.9, 0.5))
        a = ramp(t, 1.6, 0.6)
        label.draw(f, a, dy=int((1 - a) * 24))
        if sec:
            sec.draw(f, ramp(t, 3.0, 0.6))
        if src:
            src.draw(f, ramp(t, 1.0, 0.5))
        if sub:
            sub.draw(f, t)
        wm.draw(f, 0.85)
        return f

    return render, lambda: None, []


def build_bars(ctx, sc, n):
    data = load_json(sc["data"])
    L = ctx.lang
    base = data_background(ctx.W, ctx.H)
    W = ctx.W
    cw = W - 2 * ctx.mx
    title = ctx.text.block("title", tr(data["title"], L), (ctx.mx, 120, cw - 260, 84), 62, 40, "Bold", 1,
                           align="start", valign="center")
    top = 216
    subt = None
    if data.get("subtitle"):
        subt = ctx.text.block("subtitle-line", tr(data["subtitle"], L), (ctx.mx, top, cw, 56), 40, 28,
                              "Regular", 1, align="start", valign="center", fill=COL["muted"])
        top += 64
    bars = data["bars"]
    region = (top + 20, 700)
    row = min(130, (region[1] - region[0]) // len(bars))
    label_w, value_w = 560, 230
    bar_x0 = ctx.mx + label_w + 30  # LTR coordinates; mirrored for RTL
    bar_wmax = cw - label_w - 30 - value_w
    rows = []
    for k, b in enumerate(bars):
        y = region[0] + k * row
        lab_box = (ctx.sx(ctx.mx, label_w), y, label_w, row - 16)
        lab = ctx.text.block(f"bar-label-{k}", tr(b["label"], L), lab_box, 42, 26,
                             "Bold" if b.get("highlight") else "Medium", 2, align="start", valign="center")
        vtxt = b.get("text") or (("~" if b.get("approx") else "") + f"{b['value']:g}{data.get('unit', '')}")
        rows.append((y, b, lab, vtxt))
        ctx.register(f"bar-track-{k}", (ctx.sx(bar_x0, bar_wmax + value_w), y, bar_wmax + value_w, row - 16))
    call = ctx.text.block("callout", tr(data["callout"], L), (ctx.mx, 716, cw, 104), 46, 30, "Bold", 2,
                          align="start", valign="center", fill=COL["warn"]) if data.get("callout") else None
    src = ctx.source(tr(data["source"], L))
    sub = ctx.subtitle(tr(sc.get("vo"), L))
    wm = ctx.watermark()
    vf = font(48, "Black")
    fps = ctx.fps
    vmax = data.get("max") or max(b["value"] for b in bars)

    def render(i):
        t = i / fps
        f = base.copy()
        a = ramp(t, 0.2, 0.5)
        title.draw(f, a, dy=int((1 - a) * 20))
        if subt:
            subt.draw(f, ramp(t, 0.5, 0.5))
        d = ImageDraw.Draw(f)
        for k, (y, b, lab, vtxt) in enumerate(rows):
            st = 0.8 + 0.35 * k
            lab.draw(f, ramp(t, st, 0.4))
            g = ramp(t, st + 0.1, 1.1)
            bh = int((row - 16) * 0.56)
            by = y + ((row - 16) - bh) // 2
            colr = COL["warn"] if b.get("warn") else (COL["accent"] if b.get("highlight") else (156, 196, 150))
            tx = ctx.sx(bar_x0, bar_wmax)
            d.rounded_rectangle((tx, by, tx + bar_wmax, by + bh), radius=bh // 2, fill=COL["track"])
            bw = max(0, int(bar_wmax * min(1.0, b["value"] / vmax) * g))
            if bw > bh:
                bx = ctx.sx(bar_x0, bw)
                d.rounded_rectangle((bx, by, bx + bw, by + bh), radius=bh // 2, fill=colr)
            if g > 0.05:
                vx = ctx.sx(bar_x0 + bw + 20)
                d.text((vx, by + bh // 2), vtxt, font=vf, anchor="rm" if ctx.rtl else "lm",
                       fill=COL["text"] + (int(255 * min(1, g * 1.5)),), direction="ltr")
        if call:
            ca = ramp(t, 0.8 + 0.35 * len(rows) + 1.0, 0.6)
            call.draw(f, ca, dy=int((1 - ca) * 20))
        if src:
            src.draw(f, ramp(t, 1.0, 0.5))
        if sub:
            sub.draw(f, t)
        wm.draw(f, 0.85)
        return f

    return render, lambda: None, []


def draw_icon(d, kind, cx, cy, r, col, w=8):
    if kind == "upload":
        d.line((cx, cy + r * .35, cx, cy - r * .45), fill=col, width=w)
        d.line((cx - r * .3, cy - r * .15, cx, cy - r * .45, cx + r * .3, cy - r * .15), fill=col, width=w, joint="curve")
        d.line((cx - r * .5, cy + r * .2, cx - r * .5, cy + r * .5, cx + r * .5, cy + r * .5, cx + r * .5, cy + r * .2),
               fill=col, width=w, joint="curve")
    elif kind == "globe":
        rr = r * .55
        d.ellipse((cx - rr, cy - rr, cx + rr, cy + rr), outline=col, width=w)
        d.ellipse((cx - rr * .45, cy - rr, cx + rr * .45, cy + rr), outline=col, width=w - 2)
        d.line((cx - rr, cy, cx + rr, cy), fill=col, width=w - 2)
    elif kind == "lock":
        d.rounded_rectangle((cx - r * .45, cy - r * .05, cx + r * .45, cy + r * .5), radius=8, outline=col, width=w)
        d.arc((cx - r * .3, cy - r * .55, cx + r * .3, cy + r * .1), 180, 360, fill=col, width=w)
        d.line((cx - r * .3, cy - r * .25, cx - r * .3, cy - r * .05), fill=col, width=w)
        d.line((cx + r * .3, cy - r * .25, cx + r * .3, cy - r * .05), fill=col, width=w)
    elif kind == "check":
        d.line((cx - r * .4, cy, cx - r * .1, cy + r * .3, cx + r * .45, cy - r * .35), fill=col, width=w + 2, joint="curve")


def build_flow(ctx, sc, n):
    data = load_json(sc["data"])
    L = ctx.lang
    base = data_background(ctx.W, ctx.H)
    W = ctx.W
    cw = W - 2 * ctx.mx
    title = ctx.text.block("title", tr(data["title"], L), (ctx.mx, 120, cw - 260, 84), 62, 40, "Bold", 1,
                           align="start", valign="center")
    steps = data["steps"]
    k = len(steps)
    slot = cw // k
    cy, r = 330, 78
    items = []
    for j, s in enumerate(steps):
        cx_ltr = ctx.mx + slot * j + slot // 2
        cx = ctx.sx(cx_ltr)
        bx = cx - slot // 2 + 14
        ctx.register(f"node-{j}", (cx - r - 6, cy - r - 6, 2 * r + 12, 2 * r + 12))
        tl = ctx.text.block(f"step-title-{j}", tr(s["title"], L), (bx, 440, slot - 28, 112), 44, 28, "Bold", 2,
                            align="center", valign="top")
        sb = ctx.text.block(f"step-sub-{j}", tr(s["sub"], L), (bx, 556, slot - 28, 120), 32, 22, "Regular", 3,
                            align="center", valign="top", fill=COL["muted"])
        items.append((cx, s, tl, sb))
    res = ctx.text.block("result", tr(data.get("result"), L), (ctx.mx + 160, 700, cw - 320, 100), 46, 30,
                         "Bold", 1, align="center", valign="center", fill=COL["accent"]) if data.get("result") else None
    disc = ctx.source(tr(data.get("disclaimer"), L), "disclaimer")
    sub = ctx.subtitle(tr(sc.get("vo"), L))
    wm = ctx.watermark()
    fps = ctx.fps
    dur = sc["duration"]
    gap = (dur - 4.4) / max(1, k - 1)
    starts = [0.8 + j * gap for j in range(k)]
    nf = font(30, "Black")

    def render(i):
        t = i / fps
        f = base.copy()
        a = ramp(t, 0.1, 0.5)
        title.draw(f, a, dy=int((1 - a) * 20))
        d = ImageDraw.Draw(f)
        for j, (cx, s, tl, sb) in enumerate(items):
            on = ramp(t, starts[j], 0.5)
            if j > 0:  # connector from previous node
                px = items[j - 1][0]
                sgn = -1 if ctx.rtl else 1
                x0, x1 = px + sgn * (r + 16), cx - sgn * (r + 16)
                d.line((x0, cy, x1, cy), fill=COL["track"], width=8)
                p = ramp(t, starts[j] - 0.6, 0.6)
                if p > 0:
                    xe = x0 + (x1 - x0) * p
                    d.line((x0, cy, xe, cy), fill=COL["accent"], width=8)
                    if p > 0.95:
                        d.polygon([(x1, cy), (x1 - sgn * 26, cy - 18), (x1 - sgn * 26, cy + 18)], fill=COL["accent"])
            ring = tuple(int(COL["track"][c] * (1 - on) + COL["accent"][c] * on) for c in range(3))
            fill = tuple(int(COL["bg2"][c] * (1 - on) + (32, 70, 46)[c] * on) for c in range(3))
            rr = r * (1 + 0.08 * math.sin(min(1, max(0, (t - starts[j]) / 0.5)) * math.pi))
            d.ellipse((cx - rr, cy - rr, cx + rr, cy + rr), fill=fill, outline=ring, width=7)
            icol = tuple(int(COL["muted"][c] * (1 - on) + COL["text"][c] * on) for c in range(3))
            draw_icon(d, s["icon"], cx, cy, r, icol)
            # step number chip
            chx = cx + (r * 0.72 if not ctx.rtl else -r * 0.72)
            d.ellipse((chx - 24, cy - r - 4, chx + 24, cy - r + 44), fill=ring)
            d.text((chx, cy - r + 20), str(j + 1), font=nf, anchor="mm", fill=COL["bg"])
            tl.draw(f, 0.35 + 0.65 * on)
            sb.draw(f, on)
        if res:
            ra = ramp(t, starts[-1] + 0.8, 0.6)
            res.draw(f, ra, dy=int((1 - ra) * 16))
        if disc:
            disc.draw(f, ramp(t, 1.0, 0.5))
        if sub:
            sub.draw(f, t)
        wm.draw(f, 0.85)
        return f

    return render, lambda: None, []


def build_end(ctx, sc, n):
    stem = sc.get("media")
    path = find_file(stem, VIDEO_EXT + IMAGE_EXT) if stem else None
    bg = Background(ctx, stem if path else None, None, n, dim=0.62) if path else None
    base = data_background(ctx.W, ctx.H)
    W = ctx.W
    cw = W - 2 * ctx.mx
    logo_path = find_file("assets/logo", (".png", ".webp"))
    logo_box = (ctx.mx, 250, cw, 220)
    ctx.register("logo", logo_box)
    if logo_path:
        lg = Image.open(logo_path).convert("RGBA")
        sc_ = min(logo_box[2] / lg.width, logo_box[3] / lg.height, 1.0)
        lg = lg.resize((int(lg.width * sc_), int(lg.height * sc_)), Image.LANCZOS)
        logo = Layer(lg, (W - lg.width) // 2, logo_box[1] + (logo_box[3] - lg.height) // 2)
    else:
        f = font(190, "Black")
        w1, w2 = f.getlength("Farm"), f.getlength("Exc")
        img = Image.new("RGBA", (logo_box[2], logo_box[3]), (0, 0, 0, 0))
        dr = ImageDraw.Draw(img)
        x0 = (logo_box[2] - (w1 + w2)) / 2
        dr.text((x0, logo_box[3] / 2), "Farm", font=f, anchor="lm", fill=COL["text"])
        dr.text((x0 + w1, logo_box[3] / 2), "Exc", font=f, anchor="lm", fill=COL["accent"])
        logo = Layer(img, logo_box[0], logo_box[1])
    tag = ctx.text.block("tagline", tr(sc["tagline"], ctx.lang), (ctx.mx, 490, cw, 100), 72, 44, "Bold", 1,
                         align="center", valign="center")
    cta_lines = sc["cta"][ctx.lang]
    ctas = [ctx.text.block(f"cta-{j}", line, (ctx.mx + 200, 620 + j * 70, cw - 400, 62), 42, 28, "Medium", 1,
                           align="center", valign="center", fill=COL["muted"]) for j, line in enumerate(cta_lines)]
    sub = ctx.subtitle(tr(sc.get("vo"), ctx.lang)) if sc.get("subtitles", False) else None
    fps = ctx.fps

    def render(i):
        t = i / fps
        f = bg.frame(i) if bg else base.copy()
        a = ramp(t, 0.2, 0.8)
        logo.draw(f, a, dy=int((1 - a) * 30))
        tag.draw(f, ramp(t, 1.2, 0.6))
        for j, c in enumerate(ctas):
            c.draw(f, ramp(t, 2.0 + 0.4 * j, 0.6))
        if sub:
            sub.draw(f, t)
        return f

    return render, (bg.close if bg else (lambda: None)), []


BUILDERS = {"media": build_media, "bigstat": build_bigstat, "bars": build_bars, "flow": build_flow, "end": build_end}


# ---------------------------------------------------------------- audio

def probe_duration(p: Path) -> float:
    r = subprocess.run(["ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", str(p)],
                       capture_output=True, text=True)
    try:
        return float(r.stdout.strip())
    except ValueError:
        return 0.0


def fit_durations(cfg):
    """Give every scene one length for all languages: long enough for the longest
    voice-over clip (plus lead-in and a short tail), so Hebrew and English share a timeline."""
    for sc in cfg["scenes"]:
        need = sc["base_duration"]
        sc["vo_lens"], sc["vo_words"] = {}, {}
        for lang in cfg["languages"]:
            p = find_file(f"audio/vo/{lang}/{sc['id']}", AUDIO_EXT)
            if not p:
                continue
            ln = probe_duration(p)
            wj = p.with_suffix(".words.json")
            if wj.exists():
                words = json.loads(wj.read_text(encoding="utf-8"))
                sc["vo_words"][lang] = words
                if words:
                    ln = min(ln, words[-1][1] + 0.15)  # ignore trailing silence in the clip
            sc["vo_lens"][lang] = ln
            need = max(need, sc.get("vo_offset", 0.3) + ln + 0.45)
        sc["duration"] = round(need * cfg["fps"]) / cfg["fps"]

def vo_clips(cfg, lang):
    full = find_file(f"audio/vo/{lang}/full", AUDIO_EXT)
    clips, missing, t = [], [], 0.0
    for sc in cfg["scenes"]:
        p = find_file(f"audio/vo/{lang}/{sc['id']}", AUDIO_EXT)
        if p:
            clips.append((t + sc.get("vo_offset", 0.3), p))
        elif not full:
            missing.append(f"audio/vo/{lang}/{sc['id']}.wav")
        t += sc["duration"]
    if full:
        return [(0.0, full)], []
    return clips, missing


def mux_audio(cfg, lang, silent: Path, out: Path, dur: float):
    music = None
    mdir = ROOT / "audio" / "music"
    for p in sorted(mdir.iterdir()):
        if p.suffix.lower() in AUDIO_EXT:
            music = p
            break
    placeholder = music is None
    if placeholder:
        music = ROOT / "output" / "_music_bed.wav"
        if not music.exists():
            subprocess.run([sys.executable, str(ROOT / "engine" / "music.py"), str(music), "150"], check=True)
    clips, _ = vo_clips(cfg, lang)
    args = ["ffmpeg", "-v", "error", "-y", "-i", str(silent), "-stream_loop", "-1", "-i", str(music)]
    for _, p in clips:
        args += ["-i", str(p)]
    mvol = 0.30 if clips else 0.55
    fil = [f"[1:a]atrim=0:{dur:.2f},asetpts=PTS-STARTPTS,volume={mvol},afade=t=in:d=1.5,"
           f"afade=t=out:st={max(0, dur - 3):.2f}:d=3,aformat=sample_rates=48000:channel_layouts=stereo[m]"]
    if clips:
        vl = []
        for k, (st, _) in enumerate(clips):
            ms = int(st * 1000)
            fil.append(f"[{k + 2}:a]aformat=sample_rates=48000:channel_layouts=stereo,"
                       f"highpass=f=70,acompressor=threshold=0.1:ratio=3:attack=5:release=80,"
                       f"volume=1.6,adelay={ms}|{ms}[v{k}]")
            vl.append(f"[v{k}]")
        fil.append("".join(vl) + f"amix=inputs={len(vl)}:normalize=0,apad,atrim=0:{dur:.2f},asplit=2[vo][sc]")
        # music ducks under the voice (sidechain), so narration stays clear
        fil.append("[m][sc]sidechaincompress=threshold=0.02:ratio=10:attack=30:release=500:makeup=1[md]")
        fil.append(f"[md][vo]amix=inputs=2:normalize=0,atrim=0:{dur:.2f},loudnorm=I=-16:TP=-1.5:LRA=11[a]")
    else:
        fil.append(f"[m]atrim=0:{dur:.2f},loudnorm=I=-16:TP=-1.5:LRA=11[a]")
    args += ["-filter_complex", ";".join(fil), "-map", "0:v", "-map", "[a]", "-c:v", "copy",
             "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-movflags", "+faststart", str(out)]
    subprocess.run(args, check=True)
    return placeholder


# ---------------------------------------------------------------- main

def scenes_for(cfg, only):
    if not only:
        return cfg["scenes"]
    sel = [s for s in cfg["scenes"] if s["id"] in only.split(",")]
    if not sel:
        sys.exit(f"no scene matches --only {only}")
    return sel


def render(cfg, lang, args):
    out_dir = ROOT / "output"
    out_dir.mkdir(exist_ok=True)
    scenes = scenes_for(cfg, args.only)
    W, H, fps = cfg["width"], cfg["height"], cfg["fps"]
    missing_media: list[str] = []
    stills_dir = out_dir / "stills" / lang
    if args.stills:
        stills_dir.mkdir(parents=True, exist_ok=True)
    enc = None
    suffix = "-" + args.only.replace(",", "+") if args.only else ""
    silent = out_dir / f"_video-{lang}{suffix}.mp4"
    final = out_dir / f"farmexc-promo-{lang}{suffix}.mp4"
    if not (args.check or args.stills):
        enc = subprocess.Popen(["ffmpeg", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24",
                                "-s", f"{W}x{H}", "-r", str(fps), "-i", "-", "-c:v", "libx264",
                                "-preset", args.preset, "-crf", str(args.crf), "-pix_fmt", "yuv420p", str(silent)],
                               stdin=subprocess.PIPE)
    total = 0.0
    X = int(round(cfg.get("crossfade", 0.5) * fps))  # crossfade frames between scenes

    def build(sc):
        n = int(round(sc["duration"] * fps))
        ctx = Ctx(cfg, lang, sc["id"], subs=not args.no_subs, scene=sc)
        fn, close, miss = BUILDERS[sc["type"]](ctx, sc, n)
        missing_media.extend(miss)
        return n, fn, close

    built = [None] * len(scenes)
    built[0] = build(scenes[0])
    frame_no, total_frames = 0, sum(int(round(s["duration"] * fps)) for s in scenes)
    for k, sc in enumerate(scenes):
        n, fn, close = built[k]
        if k + 1 < len(scenes):
            built[k + 1] = build(scenes[k + 1])
        if args.check:
            fn(n - 1)
        elif args.stills:
            for tag, frac in (("a", 0.45), ("b", 0.92)):
                fn(int(n * frac)).convert("RGB").save(stills_dir / f"{sc['id']}-{tag}.png")
        else:
            nxt = built[k + 1] if k + 1 < len(scenes) else None
            for i in range(n):
                img = fn(i)
                if nxt and i >= n - X:
                    # next scene runs at negative local time during the overlap, so its
                    # own timing (and its voice-over) stays aligned with the soundtrack
                    j = i - n  # -X .. -1
                    a = (i - (n - X) + 1) / (X + 1)
                    a = a * a * (3 - 2 * a)
                    img = Image.blend(img, nxt[1](j), a)
                g = frame_no / fps
                edge = min(1.0, g / 0.5, (total_frames - frame_no) / fps / 0.8)
                if edge < 1:
                    img = Image.blend(Image.new("RGBA", img.size, (0, 0, 0, 255)), img, max(0.0, edge))
                enc.stdin.write(img.convert("RGB").tobytes())
                frame_no += 1
            print(f"  {sc['id']:<16} {sc['duration']:>5.1f}s  ok", flush=True)
        close()
        total += sc["duration"]
    vo_missing = vo_clips(cfg, lang)[1]
    report = missing_report(cfg, lang, missing_media, vo_missing)
    (out_dir / f"MISSING-MEDIA-{lang}.md").write_text(report, encoding="utf-8")
    if enc:
        enc.stdin.close()
        if enc.wait() != 0:
            sys.exit("ffmpeg video encode failed")
        placeholder = mux_audio(cfg, lang, silent, final, total)
        silent.unlink(missing_ok=True)
        print(f"\n[{lang}] wrote {final.relative_to(ROOT)}  ({total:.1f}s"
              f"{', synthesised music bed' if placeholder else ''})")
    elif args.stills:
        print(f"[{lang}] stills in {stills_dir.relative_to(ROOT)}")
    else:
        print(f"[{lang}] layout OK for {len(scenes)} scene(s), {total:.1f}s")
    print(f"[{lang}] missing media: {len(missing_media)} footage, {len(vo_missing)} voice-over clip(s) "
          f"-> output/MISSING-MEDIA-{lang}.md")


def missing_report(cfg, lang, media, vo):
    lines = [f"# Missing media ({lang})", "", "Drop files at these paths (any listed extension) and re-run ./render.sh.", ""]
    briefs = {s.get("media"): s.get("media_brief", "") for s in cfg["scenes"]}
    lines.append("## Footage / stills (.mp4 .mov .webm or .jpg .png)")
    lines += [f"- [ ] `{m}.mp4` — {briefs.get(m, '')}" for m in media] or ["- none"]
    opt = [s for s in cfg["scenes"] if s["type"] == "end" and s.get("media")
           and not find_file(s["media"], VIDEO_EXT + IMAGE_EXT)]
    lines += [f"- [ ] (optional) `{s['media']}.mp4` — {s.get('media_brief', '')}" for s in opt]
    if not find_file("assets/logo", (".png", ".webp")):
        lines.append("- [ ] (optional) `assets/logo.png` — transparent FarmExc logo; text wordmark is used until then")
    lines += ["", "## Voice-over (.wav .mp3 .m4a), one clip per scene or `audio/vo/%s/full.wav`" % lang]
    lines += [f"- [ ] `{v}`" for v in vo] or ["- none"]
    has_music = any(p.suffix.lower() in AUDIO_EXT for p in (ROOT / "audio" / "music").iterdir())
    lines += ["", "## Music", "- none" if has_music else
              "- [ ] `audio/music/<any>.mp3` — optional licensed track; until then engine/music.py synthesises a royalty-free bed"]
    return "\n".join(lines) + "\n"


def write_script(cfg):
    out = ["# FarmExc promo: script, timing and on-screen text", "",
           "Generated from `timeline.json` by `./render.sh --script`. Edit timeline.json, not this file.", ""]
    t = 0.0
    for sc in cfg["scenes"]:
        a, b = t, t + sc["duration"]
        out.append(f"## {sc['id']}  ({a:04.1f}s – {b:04.1f}s, {sc['duration']:.1f}s, {sc['type']})")
        if sc.get("media"):
            out.append(f"- Media slot: `{sc['media']}.mp4|.jpg` — {sc.get('media_brief', '')}")
        data = load_json(sc["data"]) if sc.get("data") else {}
        for lang in cfg["languages"]:
            on = [tr(sc.get("headline"), lang), tr(data.get("title"), lang), tr(data.get("subtitle"), lang)]
            if data.get("type") == "bigstat":
                on += [f"{data['value']} {tr(data['unit'], lang)}", tr(data["label"], lang), tr(data.get("secondary"), lang)]
            for bb in data.get("bars", []):
                on.append(f"{tr(bb['label'], lang)}: {bb.get('text') or bb['value']}{data.get('unit', '') if not bb.get('text') else ''}")
            for st in data.get("steps", []):
                on.append(f"{tr(st['title'], lang)}: {tr(st['sub'], lang)}")
            on += [tr(data.get("callout"), lang), tr(data.get("result"), lang), tr(sc.get("tagline"), lang)]
            on += sc.get("cta", {}).get(lang, [])
            words = len(tr(sc.get("vo"), lang).split())
            out.append(f"- **VO {lang}** ({words} words, ≈{words / sc['duration']:.1f} w/s): {tr(sc.get('vo'), lang)}")
            out.append(f"- On screen {lang}: " + " · ".join(x for x in on if x))
            src = tr(data.get("source") or data.get("disclaimer"), lang)
            if src:
                out.append(f"- Source line {lang}: {src}")
        out.append("")
        t = b
    out.append(f"**Total: {t:.1f}s**")
    (ROOT / "SCRIPT.md").write_text("\n".join(out) + "\n", encoding="utf-8")
    print("wrote SCRIPT.md")


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--lang", default="he", help="he | en | all")
    ap.add_argument("--only", help="comma-separated scene ids")
    ap.add_argument("--stills", action="store_true", help="write PNG stills per scene instead of video")
    ap.add_argument("--check", action="store_true", help="validate layout and list missing media")
    ap.add_argument("--script", action="store_true", help="regenerate SCRIPT.md")
    ap.add_argument("--tts", action="store_true", help="(re)generate voice-over with edge-tts first")
    ap.add_argument("--no-subs", action="store_true", help="hide narration subtitles")
    ap.add_argument("--crf", type=int, default=20)
    ap.add_argument("--preset", default="medium")
    args = ap.parse_args()
    if not shutil.which("ffmpeg"):
        sys.exit("ffmpeg not found")
    if not features.check("raqm"):
        sys.exit("Pillow was built without libraqm: Hebrew text would render wrongly. "
                 "Install libraqm (apt install libraqm0) and reinstall Pillow.")
    cfg = json.loads((ROOT / "timeline.json").read_text(encoding="utf-8"))
    for sc in cfg["scenes"]:
        sc["base_duration"] = sc["duration"]
    fit_durations(cfg)
    if args.tts:
        subprocess.run([sys.executable, str(ROOT / "engine" / "tts.py"), "--lang", args.lang], check=True)
    if args.script:
        write_script(cfg)
        return
    langs = cfg["languages"] if args.lang == "all" else [args.lang]
    try:
        for lang in langs:
            render(cfg, lang, args)
    except LayoutError as e:
        sys.exit(f"LAYOUT ERROR: {e}")


if __name__ == "__main__":
    main()
