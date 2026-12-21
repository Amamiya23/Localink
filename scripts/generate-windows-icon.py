# /// script
# dependencies = ["resvg-py==0.5.0"]
# ///
"""Render the brand SVGs into the multi-size Windows icon."""

from pathlib import Path
import struct

from resvg_py import svg_to_bytes


ROOT = Path(__file__).resolve().parent.parent
BRAND = ROOT / "assets" / "brand"
OUTPUT = BRAND / "windows" / "localink-app-icon.ico"
SIZES = (16, 20, 24, 30, 32, 36, 40, 48, 64, 80, 96, 128, 256)


def render(size):
    if size <= 48:
        variant = size if size <= 24 else 32
        source = BRAND / "windows" / f"{variant}.svg"
    else:
        source = BRAND / "localink-app-icon.svg"
    return svg_to_bytes(svg_path=str(source), width=size, height=size)


def build_ico(images):
    header = struct.pack("<HHH", 0, 1, len(images))
    directory = bytearray()
    payload = bytearray()
    offset = len(header) + 16 * len(images)
    for size, data in images:
        dim = 0 if size >= 256 else size
        directory += struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(data), offset)
        payload += data
        offset += len(data)
    return header + bytes(directory) + bytes(payload)


def main():
    images = [(size, render(size)) for size in SIZES]
    OUTPUT.write_bytes(build_ico(images))
    print(f"Wrote {OUTPUT.relative_to(ROOT)} ({len(images)} sizes, {OUTPUT.stat().st_size} bytes)")


if __name__ == "__main__":
    main()
