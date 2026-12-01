"""Export platform icons from the transparent Dropo cable-heart master."""
from pathlib import Path
from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parent.parent
SOURCE = ROOT / "store-assets/source"
ANDROID = ROOT / "flutter_app/android/app/src/main/res"
WINDOWS = ROOT / "app/assets/icons"
ICO_SIZES = [(n, n) for n in (16, 20, 24, 32, 40, 48, 64, 128, 256)]


def resized(image, size):
    return image.resize((size, size), Image.Resampling.LANCZOS)


def export():
    with Image.open(SOURCE / "app-icon-master.png") as master:
        if master.mode != "RGBA" or master.width != master.height:
            raise ValueError("Expected a transparent square RGBA master")
        art = master.crop(master.getchannel("A").getbbox())
    art.thumbnail((940, 820), Image.Resampling.LANCZOS)
    base = Image.new("RGBA", (1024, 1024))
    base.alpha_composite(art, ((1024 - art.width) // 2, (1024 - art.height) // 2))
    for state, suffix, color in (
        ("grey", "", None),
        ("green", "_connected", "#38ef96"),
        ("red", "_error", "#ff515f"),
    ):
        icon = base.copy()
        if color:
            ImageDraw.Draw(icon).ellipse((397, 770, 627, 1000), fill=color,
                                         outline="#103137", width=29)
        if state in ("grey", "red"):
            icon.save(SOURCE / f"app-icon-{state}-master.png", optimize=True)
        resized(icon, 432).save(ANDROID / f"drawable-nodpi/dropo_launcher_art{suffix}.png")
        png = resized(icon, 256)
        png.save(WINDOWS / f"icon_{state}.png")
        png.save(WINDOWS / f"icon_{state}.ico", sizes=ICO_SIZES)
    resized(base, 512).save(ROOT / "store-assets/app-icon-512.png")
    primary = resized(base, 256)
    primary.save(WINDOWS / "app_icon.png")
    for path in (WINDOWS / "app_icon.ico", ROOT / "flutter_app/windows/runner/resources/app_icon.ico"):
        primary.save(path, sizes=ICO_SIZES)
    for density, size in (("mdpi", 48), ("hdpi", 72), ("xhdpi", 96),
                          ("xxhdpi", 144), ("xxxhdpi", 192)):
        resized(base, size).save(ANDROID / f"mipmap-{density}/ic_launcher.png")


if __name__ == "__main__":
    export()
