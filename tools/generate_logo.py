#!/usr/bin/env python3
"""Build KalyxDNS's transparent brand assets from the supplied logo source.

The authoritative source is assets/logo-source.png (a Canva export delivered
with an opaque white background). This script converts the white background to
alpha, crops the mark, and renders the smaller transparent assets used by the
UI, executable, favicon and system tray.

Usage: python tools/generate_logo.py
Requires: Pillow, numpy
"""

from __future__ import annotations

import io
import struct
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parent.parent
ASSETS = ROOT / "assets"
SOURCE = ASSETS / "logo-source.png"
PREVIEW = ROOT / "tools" / "logo-preview.png"

ICON_SIZES = [16, 20, 24, 32, 40, 48, 64, 128, 256]
TRAY_SIZES = [16, 20, 24, 32, 40, 48]


def matte_white(img: Image.Image, gain: float = 1.45, floor: float = 0.012) -> Image.Image:
    """Remove a white background while keeping the colored line work crisp."""
    rgb = np.asarray(img.convert("RGB"), dtype=np.float32) / 255.0
    alpha0 = np.clip(1.0 - rgb.min(axis=2), 0.0, 1.0)
    alpha = np.clip((alpha0 - floor) / (1.0 - floor) * gain, 0.0, 1.0)
    denom = np.maximum(alpha0, 1e-5)[..., None]
    color = np.clip(1.0 - (1.0 - rgb) / denom, 0.0, 1.0)
    color = np.where(alpha[..., None] > 0.0, color, 0.0)
    out = np.concatenate([color * 255.0, alpha[..., None] * 255.0], axis=2)
    return Image.fromarray(np.clip(out, 0, 255).astype(np.uint8), "RGBA")


def trim_and_square(img: Image.Image, pad_ratio: float = 0.06, target: int = 512) -> Image.Image:
    """Crop to visible ink and center the mark on a transparent square."""
    alpha = np.asarray(img.getchannel("A"))
    ys, xs = np.where(alpha > 4)
    if len(xs) == 0:
        raise SystemExit("logo-source.png has no visible content")
    crop = img.crop((int(xs.min()), int(ys.min()), int(xs.max()) + 1, int(ys.max()) + 1))
    side = int(round(max(crop.size) * (1.0 + pad_ratio * 2.0)))
    canvas = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    offset = ((side - crop.width) // 2, (side - crop.height) // 2)
    canvas.alpha_composite(crop, offset)
    if canvas.size == (target, target):
        return canvas
    return resize_rgba(canvas, target)


def resize_rgba(img: Image.Image, size: int) -> Image.Image:
    """Resize with premultiplied alpha to avoid white/dark edge fringes."""
    arr = np.asarray(img.convert("RGBA"), dtype=np.float32) / 255.0
    premultiplied = arr.copy()
    premultiplied[..., :3] *= arr[..., 3:4]
    pm = Image.fromarray(np.clip(premultiplied * 255.0, 0, 255).astype(np.uint8), "RGBA")
    pm = pm.resize((size, size), Image.Resampling.LANCZOS)
    out = np.asarray(pm, dtype=np.float32) / 255.0
    alpha = np.maximum(out[..., 3:4], 1e-5)
    out[..., :3] = np.clip(out[..., :3] / alpha, 0.0, 1.0)
    return Image.fromarray(np.clip(out * 255.0, 0, 255).astype(np.uint8), "RGBA")


def make_active(master: Image.Image) -> Image.Image:
    return master.copy()


def make_passive(master: Image.Image) -> Image.Image:
    """Neutral gray monochrome variant for auto-DNS-off / passive state."""
    arr = np.asarray(master, dtype=np.float32) / 255.0
    rgb, alpha = arr[..., :3], arr[..., 3]
    lum = (0.2126 * rgb[..., 0] + 0.7152 * rgb[..., 1] + 0.0722 * rgb[..., 2])[..., None]
    gray = np.clip(0.62 + 0.32 * lum, 0.0, 1.0)
    rgb = np.repeat(gray, 3, axis=2)
    out = np.concatenate([rgb, alpha[..., None]], axis=2)
    return Image.fromarray(np.clip(out * 255.0, 0, 255).astype(np.uint8), "RGBA")


def make_warning(master: Image.Image) -> Image.Image:
    """Active mark with a compact amber warning indicator for failures."""
    out = master.copy()
    draw = ImageDraw.Draw(out)
    w, h = out.size
    radius = w * 0.19
    cx, cy = w - radius - w * 0.03, h - radius - h * 0.03
    halo = radius + w * 0.035
    draw.ellipse([cx - halo, cy - halo, cx + halo, cy + halo], fill=(12, 15, 20, 255))
    draw.ellipse([cx - radius, cy - radius, cx + radius, cy + radius], fill=(245, 158, 11, 255))
    draw.rectangle([cx - radius * 0.15, cy - radius * 0.55, cx + radius * 0.15, cy + radius * 0.12], fill=(18, 22, 31, 255))
    draw.ellipse([cx - radius * 0.18, cy + radius * 0.30, cx + radius * 0.18, cy + radius * 0.66], fill=(18, 22, 31, 255))
    return out


def ico_bitmap_entry(img: Image.Image) -> bytes:
    """Encode an RGBA image as a 32-bit bottom-up DIB with AND mask."""
    width, height = img.size
    rgba = np.asarray(img.convert("RGBA"), dtype=np.uint8)
    bgra = rgba[::-1, :, [2, 1, 0, 3]]
    xor_data = bgra.tobytes()
    row_bytes = ((width + 31) // 32) * 4
    and_data = bytearray(row_bytes * height)
    alpha = rgba[::-1, :, 3]
    for y in range(height):
        for x in range(width):
            if alpha[y, x] < 128:
                and_data[y * row_bytes + x // 8] |= 0x80 >> (x % 8)
    header = struct.pack(
        "<IIIHHIIIIII",
        40,                 # biSize
        width,              # biWidth
        height * 2,         # biHeight (XOR + AND)
        1,                  # biPlanes
        32,                 # biBitCount
        0,                  # biCompression = BI_RGB
        len(xor_data) + len(and_data),
        0, 0, 0, 0,
    )
    return header + xor_data + bytes(and_data)


def write_ico(path: Path, frames: list[tuple[int, Image.Image]]) -> None:
    """Write a multi-frame ICO: 256 px as PNG, smaller frames as DIBs."""
    entries = []
    payloads = []
    offset = 6 + 16 * len(frames)
    for size, img in frames:
        if size >= 256:
            buf = io.BytesIO()
            img.save(buf, format="PNG", optimize=True)
            data = buf.getvalue()
        else:
            data = ico_bitmap_entry(img)
        width_byte = 0 if size >= 256 else size
        entries.append(struct.pack("<BBBBHHII", width_byte, width_byte, 0, 0, 1, 32, len(data), offset))
        payloads.append(data)
        offset += len(data)
    with open(path, "wb") as handle:
        handle.write(struct.pack("<HHH", 0, 1, len(frames)))
        for entry in entries:
            handle.write(entry)
        for data in payloads:
            handle.write(data)


def ico_frames(master: Image.Image, sizes: list[int]) -> list[tuple[int, Image.Image]]:
    return [(size, resize_rgba(master, size)) for size in sizes]


def build_preview(active: Image.Image, passive: Image.Image, warning: Image.Image) -> None:
    """Contact sheet showing all three states on dark and light surfaces."""
    sizes = [64, 48, 32, 24, 16]
    cell_w, cell_h = 400, 104
    backgrounds = [(12, 15, 20), (24, 29, 40), (232, 236, 242)]
    variants = [("Aktif", active), ("Pasif", passive), ("Uyarı", warning)]
    sheet = Image.new("RGB", (cell_w * 3, cell_h * 3), (12, 15, 20))
    label = ImageDraw.Draw(sheet)
    for row, bg in enumerate(backgrounds):
        for col, (name, variant) in enumerate(variants):
            panel = Image.new("RGB", (cell_w, cell_h), bg)
            x = 18
            for size in sizes:
                frame = resize_rgba(variant, size)
                panel.paste(frame, (x, (cell_h - size) // 2), frame)
                x += size + 18
            sheet.paste(panel, (col * cell_w, row * cell_h))
            text_color = (20, 26, 36) if row == 2 else (150, 162, 180)
            label.text((cell_w * col + 16, row * cell_h + 6), name, fill=text_color)
    sheet.save(PREVIEW, format="PNG", optimize=True)


def main() -> None:
    if not SOURCE.exists():
        raise SystemExit(f"missing source logo: {SOURCE}")
    master = trim_and_square(matte_white(Image.open(SOURCE)))
    active = make_active(master)
    passive = make_passive(master)
    warning = make_warning(master)

    master.save(ASSETS / "logo.png", format="PNG", optimize=True)
    write_ico(ASSETS / "logo.ico", ico_frames(active, ICON_SIZES))
    write_ico(ASSETS / "tray-active.ico", ico_frames(active, TRAY_SIZES))
    write_ico(ASSETS / "tray-passive.ico", ico_frames(passive, TRAY_SIZES))
    write_ico(ASSETS / "tray-warning.ico", ico_frames(warning, TRAY_SIZES))
    build_preview(active, passive, warning)
    print("Generated:", ASSETS / "logo.png", ASSETS / "logo.ico", "and tray variants")


if __name__ == "__main__":
    main()
