# Puts cutouts of the window (docs/fragments/*.png, at the window's own scale) side by side, each
# with a bubble that says what it is, in the style of docs/annotate.py.
# Usage: python3 docs/features.py docs/features.png
import os
import sys
from PIL import Image, ImageDraw, ImageFont, ImageFilter

out = sys.argv[1]
here = os.path.join(os.path.dirname(os.path.abspath(__file__)), "fragments")
S = 4  # bubbles and arrows drawn 4x and scaled down: smooth edges
font = ImageFont.truetype("/usr/share/fonts/truetype/ubuntu/UbuntuSans[wdth,wght].ttf", 16 * S)
font.set_variation_by_axes([100, 600])
INK, PAPER = (46, 52, 54, 255), (252, 252, 251, 255)
FILL, EDGE = (222, 222, 222, 255), (55, 58, 60, 255)
PAD_X, PAD_Y, LINE = 8, 4, 21
GAP = 36  # between cutouts

# Two rows, each from the left, with the same gap everywhere. In a row the bubbles end at one
# height and the cutouts under them start at one height too.
# Each cutout: (file, what it is, where on it the arrow points: x from its left)
ROWS = [
    [("perm", ["Claude asks before it changes", "something, and shows the change"], 290),
     ("usage", ["Session and weekly limits,", "and when they reset"], 134),
     ("projmenu", ["Switch projects,", "or make a new one"], 64),
     ("mainmenu", ["All sessions, projects,", "shortcuts and more"], 109)],
    [("project", ["Each project has a name, an icon,", "a folder and a Claude account"], 320),
     ("prefs", ["Preferences: the font and the mode of new tabs,", "and further down the To Do file, the browser", "for links, and AWS Vault"], 320)],
]

def width(lines):
    return max(font.getlength(l) for l in lines) / S + 2 * PAD_X

def above(lines):
    """The room above a cutout: its bubble and a short arrow."""
    return LINE * len(lines) + 2 * PAD_Y + 20

shots = [[(Image.open(os.path.join(here, f + ".png")).convert("RGBA"), lines, ax) for f, lines, ax in row] for row in ROWS]
places = []  # (image, x, y, lines, ax, bubble top); y is the cutout's top
top = 0
for row in shots:
    room = max(above(lines) for _, lines, _ in row)
    x = 0
    for im, lines, ax in row:
        places.append((im, x, top + room, lines, ax, top + room - above(lines) + 2))  # bubbles end at one height
        x += im.width + GAP
    top += room + max(im.height for im, _, _ in row) + GAP
cw = max(x + im.width for im, x, *_ in places)
ch = max(y + im.height for im, _, y, *_ in places) + 20
img = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
big = Image.new("RGBA", (cw * S, ch * S), (0, 0, 0, 0))
d = ImageDraw.Draw(big)

shadow = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
for im, x, y, *_ in places:
    ImageDraw.Draw(shadow).rounded_rectangle((x, y + 4, x + im.width, y + im.height + 4), 10, fill=(0, 0, 0, 90))
img = Image.alpha_composite(img, shadow.filter(ImageFilter.GaussianBlur(10)))
for im, x, y, *_ in places:
    mask = Image.new("L", im.size, 0)
    ImageDraw.Draw(mask).rounded_rectangle((0, 0, im.width - 1, im.height - 1), 10, fill=255)
    img.paste(im, (x, y), mask)

w, e, hs = 0.5 * S, 0.75 * S, 5 * S   # half the shaft, outline, half the head
for im, x, y, lines, ax, by0 in places:
    bw, bh = width(lines), LINE * len(lines) + 2 * PAD_Y
    tx = x + ax
    bx0 = min(max(tx - bw / 2, x), x + im.width - bw)  # over its cutout, the arrow under it
    box = [v * S for v in (bx0, by0, bx0 + bw, by0 + bh)]
    d.rounded_rectangle(box, radius=7 * S, fill=PAPER, outline=EDGE, width=S)
    for i, l in enumerate(lines):
        d.text(((bx0 + bw / 2) * S, (by0 + PAD_Y + LINE * (i + .5)) * S), l, font=font, fill=INK, anchor="mm")
    # the arrow: down from the bubble, open at its start, to a little above the cutout
    x0, y0, y1 = tx * S, (by0 + bh) * S - S, (y - 4) * S
    for edge in (True, False):
        o, c = (e, EDGE) if edge else (0, FILL)
        hy = y1 - hs * 1.2
        d.polygon([(x0 - w - o, y0), (x0 + w + o, y0), (x0 + w + o, hy), (x0 - w - o, hy)], fill=c)
        d.polygon([(x0, y1 + o * 1.6), (x0 - hs - o * 1.4, hy - o), (x0 + hs + o * 1.4, hy - o)], fill=c)

img = Image.alpha_composite(img, big.resize((cw, ch), Image.LANCZOS))
img = img.crop(img.getchannel("A").point(lambda a: 255 if a > 60 else 0).getbbox())
M = 4  # a little room all round
framed = Image.new("RGBA", (img.width + 2 * M, img.height + 2 * M), (0, 0, 0, 0))
framed.paste(img, (M, M))
img = framed
img.save(out, optimize=True)
print(img.size)
