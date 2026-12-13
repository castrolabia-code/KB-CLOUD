#!/usr/bin/env python3
"""Regenerates packages/design-system/assets/brand/kb-cloud.ico (the cloud of
the official logo on its own graphite) for the Windows apps and tray icon, and the Android launcher icons.
Dev-only tool; needs Pillow (pip install pillow)."""
from pathlib import Path
from PIL import Image

root = Path(__file__).resolve().parent.parent
brand = root / "packages/design-system/assets/brand"
im = Image.open(brand / "kb-cloud-valhalla-logo.jpg")
s = im.size[0] / 1000  # crop coordinates are for a 1000 px wide logo
c = im.crop((int(200 * s), int(170 * s), int(790 * s), int(620 * s)))
side = max(c.size)
sq = Image.new("RGB", (side, side), c.getpixel((2, 2)))
sq.paste(c, ((side - c.size[0]) // 2, (side - c.size[1]) // 2))
sq.resize((256, 256), Image.LANCZOS).save(brand / "kb-cloud.ico", sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)], bitmap_format="bmp")  # WPF's decoder rejects PNG entries
print("wrote", brand / "kb-cloud.ico")

# Android launcher icons (legacy square PNGs; minSdk 29 still accepts them).
res = root / "apps/android/app/src/main/res"
for density, px in {"mdpi": 48, "hdpi": 72, "xhdpi": 96, "xxhdpi": 144, "xxxhdpi": 192}.items():
    d = res / f"mipmap-{density}"
    d.mkdir(parents=True, exist_ok=True)
    sq.resize((px, px), Image.LANCZOS).save(d / "ic_launcher.png", optimize=True)
print("wrote Android launcher icons")
