#!/usr/bin/env python3
"""Build NoAd launcher icons and app artwork from the supplied logo image."""
from pathlib import Path
from PIL import Image, ImageChops

ROOT = Path(__file__).resolve().parents[1]
SRC = ROOT / "assets" / "noad-source.png"
RES = ROOT / "app" / "res"

# Densities and launcher sizes (px).
DENSITIES = {
    "mdpi": 48,
    "hdpi": 72,
    "xhdpi": 96,
    "xxhdpi": 144,
    "xxxhdpi": 192,
}
ADAPTIVE = {
    "mdpi": 108,
    "hdpi": 162,
    "xhdpi": 216,
    "xxhdpi": 324,
    "xxxhdpi": 432,
}


def wordmark_rgba(src: Image.Image) -> Image.Image:
    """Crop the supplied black-on-white wordmark and return black RGBA art."""
    rgb = src.convert("RGB")
    gray = rgb.convert("L")
    # Bounding box of anything that is not near-white, so antialiased edges are kept.
    nonwhite = gray.point(lambda p: 255 if p < 245 else 0)
    box = nonwhite.getbbox()
    if not box:
        raise SystemExit("no logo pixels found in source image")
    x0, y0, x1, y1 = box
    pad = 10
    crop = gray.crop((max(0, x0 - pad), max(0, y0 - pad), min(gray.width, x1 + pad), min(gray.height, y1 + pad)))
    # Black ink with alpha derived from darkness. This reproduces the supplied
    # logo on the icon backgrounds while preserving smooth antialiasing.
    alpha = crop.point(lambda p: 255 - p)
    alpha = alpha.point(lambda p: 0 if p < 8 else p)
    bbox = alpha.getbbox()
    if bbox:
        alpha = alpha.crop(bbox)
    black = Image.new("L", alpha.size, 0)
    alpha = ImageChops.multiply(alpha, Image.new("L", alpha.size, 255))
    out = Image.merge("RGBA", (black, black, black, alpha))
    return out


def rounded_mask(size: int, radius: int) -> Image.Image:
    # Supersample for a smooth squircle-like iOS corner.
    ss = 4
    w = size * ss
    mask = Image.new("L", (w, w), 0)
    from PIL import ImageDraw
    d = ImageDraw.Draw(mask)
    d.rounded_rectangle((0, 0, w - 1, w - 1), radius=radius * ss, fill=255)
    return mask.resize((size, size), Image.LANCZOS)


def fit_logo(logo: Image.Image, max_width: int) -> Image.Image:
    w, h = logo.size
    nw = min(max_width, w)
    nh = max(1, round(h * nw / w))
    return logo.resize((nw, nh), Image.LANCZOS)


def legacy_icon(logo: Image.Image, size: int) -> Image.Image:
    # 4x master then LANCZOS downscale gives crisp edges at every density.
    master = 1024
    canvas = Image.new("RGBA", (master, master), (0, 0, 0, 0))
    white = Image.new("RGBA", (master, master), (255, 255, 255, 255))
    mask = rounded_mask(master, 228)
    canvas.paste(white, (0, 0), mask)
    # Very subtle hairline so a white icon remains visible on a white wallpaper.
    from PIL import ImageDraw
    d = ImageDraw.Draw(canvas)
    d.rounded_rectangle((2, 2, master - 3, master - 3), radius=226, outline=(214, 214, 219, 255), width=4)
    fitted = fit_logo(logo, round(master * 0.84))
    canvas.alpha_composite(fitted, ((master - fitted.width) // 2, (master - fitted.height) // 2))
    return canvas.resize((size, size), Image.LANCZOS)


def adaptive_foreground(logo: Image.Image, size: int) -> Image.Image:
    canvas = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    fitted = fit_logo(logo, round(size * 0.61))
    canvas.alpha_composite(fitted, ((size - fitted.width) // 2, (size - fitted.height) // 2))
    return canvas


def main() -> None:
    src = Image.open(SRC)
    logo = wordmark_rgba(src)
    print(f"logo art: {logo.size}")

    for density, size in DENSITIES.items():
        d = RES / f"mipmap-{density}"
        d.mkdir(parents=True, exist_ok=True)
        legacy_icon(logo, size).save(d / "ic_launcher.png", "PNG", optimize=True)

    for density, size in ADAPTIVE.items():
        d = RES / f"mipmap-{density}"
        d.mkdir(parents=True, exist_ok=True)
        adaptive_foreground(logo, size).save(d / "ic_launcher_foreground.png", "PNG", optimize=True)

    # Documentation / store-style preview.
    docs = ROOT / "docs"
    docs.mkdir(exist_ok=True)
    legacy_icon(logo, 512).save(docs / "icon.png", "PNG", optimize=True)
    legacy_icon(logo, 1024).save(docs / "icon-1024.png", "PNG", optimize=True)
    logo.save(docs / "wordmark.png", "PNG", optimize=True)


if __name__ == "__main__":
    main()
