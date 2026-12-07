# Puts cutouts of the window (docs/fragments/*.png, at the window's own scale) side by side, each
# with a bubble that says what it is, in the style of docs/annotate.py.
# Usage: python3 docs/features.py docs/features.png [layout.json]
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

# The two dialogs on the left, one above the other; the small ones to their right. The gap is the
# same everywhere. Each cutout: (file, what it is, where on it the arrow points: x from its left)
CUTS = {
    "project": (["Each project has a name, an icon, a folder, a Claude account,", "a To Do file, and AWS Vault. Defaults are in the settings."], 320),
    "prefs": (["Preferences: the font and the default permission", "mode, and further down the To Do file, the browser", "for links, and AWS Vault"], 320),
    "perm": (["Claude asks before it changes", "something, and shows the change"], 290),
    "usage": (["Session and weekly limits,", "and when they reset"], 134),
    "projmenu": (["Switch projects,", "or make a new one"], 64),
    "colors": (["The prompt in one of 24 colors,", "or any other"], 170),
}

def width(lines):
    return max(font.getlength(l) for l in lines) / S + 2 * PAD_X

def above(lines):
    """The room above a cutout: its bubble and a short arrow."""
    return LINE * len(lines) + 2 * PAD_Y + 20

places = []  # (image, x, y, lines, ax, bubble top); y is the cutout's top

def place(name, x, top):
    """Puts a cutout with its bubble at x, the bubble's room starting at top. Returns its bottom."""
    im = Image.open(os.path.join(here, name + ".png")).convert("RGBA")
    lines, ax = CUTS[name]
    y = top + above(lines)
    places.append((im, round(x), y, lines, ax, top + 2))
    return y + im.height

# Left: the permission request, Preferences under it, and the project menu beside them. Right: Project
# Settings, the color grid and the usage limits under it. The upper cutouts start at one height,
# the lower ones end at one height; the color grid and the usage limits line up with the edges of
# Project Settings. Each entry is where a cutout's room (its bubble, then the cutout) starts.
def size(name):
    return Image.open(os.path.join(here, name + ".png")).size

def room(name):
    return above(CUTS[name][0])

first = max(room(n) for n in ("perm", "projmenu", "project"))  # where the upper cutouts start
LAYOUT = {"perm": (0, first - room("perm"))}
LAYOUT["projmenu"] = (max(size("perm")[0], size("prefs")[0]) + GAP, first - room("projmenu"))
px = LAYOUT["projmenu"][0] + size("projmenu")[0] + GAP
LAYOUT["project"] = (px, first - room("project"))
lower = max(size("colors")[1] + room("colors"), size("usage")[1] + room("usage"))
end = max(first + size("perm")[1] + GAP + room("prefs") + size("prefs")[1],  # where the lower
          first + size("project")[1] + GAP + lower)                         # cutouts end
LAYOUT["prefs"] = (0, end - size("prefs")[1] - room("prefs"))
LAYOUT["colors"] = (px, end - size("colors")[1] - room("colors"))
LAYOUT["usage"] = (px + size("project")[0] - size("usage")[0], end - size("usage")[1] - room("usage"))
if len(sys.argv) > 2:  # another layout, as JSON in that form
    import json
    LAYOUT = json.load(open(sys.argv[2]))
for name, (x, top) in LAYOUT.items():
    place(name, x, top)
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
