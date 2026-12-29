"""sheet.py <folder> <out.png> <mode> <component,…> [state]: every demo of these components, arene's left and ours right, tallest first, in pages."""
import sys
from PIL import Image, ImageChops, ImageDraw

root, out, mode, names = sys.argv[1:5]
state = sys.argv[5] if len(sys.argv) > 5 else "rest"
ground, ink = ((14, 14, 14), (150, 150, 150)) if mode == "dark" else ((205, 205, 205), (70, 70, 70))
cells = []
for c in names.split(","):
    seen = set()
    for line in open(f"{root}/jobs-{c}.tsv"):
        demo = line.split("\t")[1]
        if demo in seen or demo.endswith("--playground") or "--playground--" in demo:
            continue
        seen.add(demo)
        try:
            pair = [Image.open(f"{root}/{side}/{demo}@{state}-{mode}.png").convert("RGB") for side in ("theirs", "ours")]
        except FileNotFoundError:
            continue
        # What is drawn, without the empty page to its right and under it.
        used = [ImageChops.difference(p, Image.new("RGB", p.size, p.getpixel((0, p.height - 1)))).getbbox() or (0, 0, 40, 40) for p in pair]
        right, low = max(max(u[2] for u in used) + 24, 200), max(u[3] for u in used) + 24
        pair = [p.crop((0, 0, min(right, p.width), min(low, p.height))) for p in pair]
        w, h = max(p.width for p in pair), min(max(p.height for p in pair), 1400)
        cell = Image.new("RGB", (2 * w + 12, h + 30), ground)
        ImageDraw.Draw(cell).text((4, 6), demo, fill=ink, font_size=18)
        for i, p in enumerate(pair):
            cell.paste(p.crop((0, 0, p.width, min(p.height, h))), (i * (w + 12), 30))
        cells.append(cell)

WIDE, TALL = 2800, 2600
cells.sort(key=lambda c: -c.height)
pages, x, y, row = [[]], 12, 12, 0
for c in cells:
    if x + c.width + 12 > WIDE and x > 12:
        x, y, row = 12, y + row + 24, 0
    if y + c.height > TALL and pages[-1]:
        pages.append([])
        x, y, row = 12, 12, 0
    pages[-1].append((c, x, y))
    x, row = x + c.width + 40, max(row, c.height)
for n, page in enumerate(pages, 1):
    sheet = Image.new("RGB", (max(x + c.width for c, x, _ in page) + 12, max(y + c.height for c, _, y in page) + 12), ground)
    for c, x, y in page:
        sheet.paste(c, (x, y))
    sheet.save(out.replace(".png", f"-{n}.png"))
    print(out.replace(".png", f"-{n}.png"), sheet.size)
