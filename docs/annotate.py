# Puts a screenshot of the window (1400x850) on a light background, with arrows to its features.
# Usage: python3 docs/annotate.py window.png docs/conversation.png (positions are for that screenshot)
import sys
from PIL import Image, ImageDraw, ImageFont, ImageFilter
src, out = sys.argv[1], sys.argv[2]
shot = Image.open(src).convert("RGBA")
W, H = shot.size
L, R, T, Bm = 250, 270, 110, 110
cw, ch = W + L + R, H + T + Bm
img = Image.new("RGBA", (cw, ch), (246, 245, 244, 255))
sh = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
ImageDraw.Draw(sh).rounded_rectangle((L, T + 6, L + W, T + H + 6), 14, fill=(0, 0, 0, 90))
img = Image.alpha_composite(img, sh.filter(ImageFilter.GaussianBlur(14)))
mask = Image.new("L", (W, H), 0)
ImageDraw.Draw(mask).rounded_rectangle((0, 0, W - 1, H - 1), 12, fill=255)
img.paste(shot, (L, T), mask)

S = 4  # arrows and text drawn 4x and scaled down: smooth edges
big = Image.new("RGBA", (cw * S, ch * S), (0, 0, 0, 0))
d = ImageDraw.Draw(big)
font = ImageFont.truetype("/usr/share/fonts/truetype/ubuntu/UbuntuSans[wdth,wght].ttf", 24 * S)
try:
    font.set_variation_by_axes([100, 600])
except Exception:
    pass
INK, LIGHT = (46, 52, 54, 255), (235, 235, 235, 255)
FILL, EDGE = (222, 222, 222, 255), (55, 58, 60, 255)
arrows = []

def arrow(p, q):
    arrows.append((p, q))

def draw_arrows():
    w, e, hs = 1 * S, 1 * S, 7 * S   # half the shaft, outline, half the head
    for edge in (True, False):
        for p, q in arrows:
            (x0, y0), (x1, y1) = [(a * S, b * S) for a, b in (p, q)]
            dx, dy = (x1 > x0) - (x1 < x0), (y1 > y0) - (y1 < y0)
            hx, hy = x1 - dx * hs * 1.2, y1 - dy * hs * 1.2   # base of the head
            px, py = -dy, dx
            o = e if edge else 0
            # shaft as a rectangle
            ax, ay = x0 - dx * o, y0 - dy * o
            d.polygon([(ax + px * (w + o), ay + py * (w + o)), (hx + px * (w + o), hy + py * (w + o)),
                       (hx - px * (w + o), hy - py * (w + o)), (ax - px * (w + o), ay - py * (w + o))],
                      fill=EDGE if edge else FILL)
            head = [(x1 + dx * o * 1.6, y1 + dy * o * 1.6),
                    (hx + px * (hs + o * 1.4) - dx * o, hy + py * (hs + o * 1.4) - dy * o),
                    (hx - px * (hs + o * 1.4) - dx * o, hy - py * (hs + o * 1.4) - dy * o)]
            d.polygon(head, fill=EDGE if edge else FILL)

def text(s, at, anchor, color=INK):
    d.text((at[0] * S, at[1] * S), s, font=font, fill=color, anchor=anchor)
    return [v / S for v in d.textbbox((at[0] * S, at[1] * S), s, font=font, anchor=anchor)]

def down(s, x, target_y, anchor="ms", tx=None, y=62):
    """A label above the window and an arrow straight down to the target."""
    tx = x if tx is None else tx
    x0, y0, x1, y1 = text(s, (L + x, y), anchor)
    arrow((L + tx, y1 + 10), (L + tx, T + target_y))

def up(s, x, target_y, anchor="mt", tx=None, y=None, color=INK):
    """A label below and an arrow straight up to the target."""
    tx = x if tx is None else tx
    x0, y0, x1, y1 = text(s, (L + x, T + H + 60 if y is None else T + y), anchor, color)
    arrow((L + tx, y0 - 10), (L + tx, T + target_y))

def left(s, y, target_x):
    x0, y0, x1, y1 = text(s, (L - 30, T + y), "rm")
    arrow((x1 + 10, T + y), (L + target_x, T + y))

def right(s, y, target_x, lines=()):
    x0, y0, x1, y1 = text(s, (L + W + 30, T + y), "lm")
    for i, l in enumerate(lines):
        text(l, (L + W + 30, T + y + 30 * (i + 1)), "lm")
    arrow((x0 - 10, T + y), (L + target_x, T + y))

# top
down("Projects", 60, 8)
down("Tabs", 300, 56)
down("Splits", 957, 56)
down("To Do", 1166, 8, "rs", tx=1149)
down("Usage limits", 1182, 8, "ls", tx=1197)
# left
left("Work, folded", 197, 26)
left("Tables", 418, 26)
left("File links", 456, 38)
# inside, in light text where it is empty
up("Message times", 962, 352, "rt", tx=943, y=560, color=LIGHT)
up("Show done", 1293, 132, y=470, color=LIGHT)
# right
right("To Do list,", 302, 1388, lines=["kept by Claude"])
# bottom
up("Permission mode", 72, 846, "rt", tx=60)
up("Model", 145, 846)
up("Context", 196, 846, "lt", tx=206)
draw_arrows()
small = big.resize((cw, ch), Image.LANCZOS)
img = Image.alpha_composite(img, small)
img.convert("RGB").save(out, optimize=True)
print(img.size)
