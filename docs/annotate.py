# Puts a screenshot of the window (1720x900) on a transparent background, with arrows to its features.
# Usage: python3 docs/annotate.py docs/fragments/window.png docs/conversation.png (positions are for that screenshot)
import sys
from PIL import Image, ImageDraw, ImageFont, ImageFilter
src, out = sys.argv[1], sys.argv[2]
shot = Image.open(src).convert("RGBA")
W, H = shot.size
S = 4  # arrows and text drawn 4x and scaled down: smooth edges
font = ImageFont.truetype("/usr/share/fonts/truetype/ubuntu/UbuntuSans[wdth,wght].ttf", 16 * S)
try:
    font.set_variation_by_axes([100, 600])
except Exception:
    pass
PAD_X, PAD_Y, LINE = 8, 4, 21

def width(lines):
    lines = [lines] if isinstance(lines, str) else lines
    return max(font.getlength(l) for l in lines) / S + 2 * PAD_X

# The bubbles at the sides are all as wide, and close to the window.
NEEDS = ["What needs you", "comes first"]
NEW = ["What came in by", "mail, chat, Jira"]
DOCK = ["Goes to any side", "of the window"]
QUESTION = ["Checks Terminus", "offers to run"]
TODO = ["A list Terminus", "keeps up to date"]
RUNNING = ["All sessions, on", "all computers"]
SIDE = max(width(l) for l in (NEEDS, NEW, DOCK, QUESTION, TODO, RUNNING))
GAP = 22  # between the side bubbles and the window
L = R = round(SIDE + GAP + 12)
T, Bm = 110, 30
cw, ch = W + L + R, H + T + Bm
img = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
sh = Image.new("RGBA", (cw, ch), (0, 0, 0, 0))
ImageDraw.Draw(sh).rounded_rectangle((L, T + 6, L + W, T + H + 6), 14, fill=(0, 0, 0, 90))
img = Image.alpha_composite(img, sh.filter(ImageFilter.GaussianBlur(14)))
mask = Image.new("L", (W, H), 0)
ImageDraw.Draw(mask).rounded_rectangle((0, 0, W - 1, H - 1), 12, fill=255)
img.paste(shot, (L, T), mask)

big = Image.new("RGBA", (cw * S, ch * S), (0, 0, 0, 0))
d = ImageDraw.Draw(big)
INK, PAPER = (46, 52, 54, 255), (252, 252, 251, 255)
FILL, EDGE = (222, 222, 222, 255), (55, 58, 60, 255)
arrows = []

def arrow(*points):
    """An arrow through the points, straight between them and with its head at the last."""
    arrows.append(points)

def draw_arrows():
    w, e, hs = 0.5 * S, 0.75 * S, 5 * S   # half the shaft, outline, half the head
    for edge in (True, False):
        o = e if edge else 0
        color = EDGE if edge else FILL
        for points in arrows:
            pts = [(a * S, b * S) for a, b in points]
            last = len(pts) - 2
            for i in range(last + 1):
                (x0, y0), (x1, y1) = pts[i], pts[i + 1]
                dx, dy = (x1 > x0) - (x1 < x0), (y1 > y0) - (y1 < y0)
                px, py = -dy, dx
                # The first part is open at its start: it begins in the bubble's border. At a
                # bend the parts go on past it, so that they join square.
                ax, ay = (x0 - dx * S, y0 - dy * S) if i == 0 else (x0 - dx * (w + o), y0 - dy * (w + o))
                if i == last:
                    bx, by = x1 - dx * hs * 1.2, y1 - dy * hs * 1.2   # the base of the head
                else:
                    bx, by = x1 + dx * (w + o), y1 + dy * (w + o)
                d.polygon([(ax + px * (w + o), ay + py * (w + o)), (bx + px * (w + o), by + py * (w + o)),
                           (bx - px * (w + o), by - py * (w + o)), (ax - px * (w + o), ay - py * (w + o))],
                          fill=color)
                if i == last:
                    d.polygon([(x1 + dx * o * 1.6, y1 + dy * o * 1.6),
                               (bx + px * (hs + o * 1.4) - dx * o, by + py * (hs + o * 1.4) - dy * o),
                               (bx - px * (hs + o * 1.4) - dx * o, by - py * (hs + o * 1.4) - dy * o)],
                              fill=color)

bubbles = []

def bubble(lines, x, y, anchor, w=None):
    """A label in a bubble, as wide as its text or w. anchor: l/m/r for x, t/m/b for y, as the
    bubble's edge or middle. Returns the bubble's box."""
    lines = [lines] if isinstance(lines, str) else lines
    w = w or width(lines)
    h = LINE * len(lines) + 2 * PAD_Y
    x0 = {"l": x, "m": x - w / 2, "r": x - w}[anchor[0]]
    y0 = {"t": y, "m": y - h / 2, "b": y - h}[anchor[1]]
    bubbles.append((lines, (x0, y0, x0 + w, y0 + h)))
    return x0, y0, x0 + w, y0 + h

def draw_bubbles():
    for lines, (x0, y0, x1, y1) in bubbles:
        d.rounded_rectangle([v * S for v in (x0, y0, x1, y1)], radius=7 * S, fill=PAPER, outline=EDGE, width=S)
        for i, l in enumerate(lines):
            d.text(((x0 + x1) / 2 * S, (y0 + PAD_Y + LINE * (i + .5)) * S), l, font=font, fill=INK, anchor="mm")

def down(s, x, target_y, anchor="mb", tx=None, y=72):
    """A bubble above the window and an arrow straight down from it to the target."""
    tx = x if tx is None else tx
    x0, y0, x1, y1 = bubble(s, L + x, y, anchor)
    arrow((L + tx, y1), (L + tx, T + target_y))

def up(s, x, target_y, anchor="mt", tx=None, y=None):
    """A bubble below the target and an arrow straight up from it."""
    tx = x if tx is None else tx
    x0, y0, x1, y1 = bubble(s, L + x, T + H + 50 if y is None else T + y, anchor)
    arrow((L + tx, y0), (L + tx, T + target_y))

def left(s, y, target_x):
    x0, y0, x1, y1 = bubble(s, L - GAP, T + y, "rm", SIDE)
    arrow((x1, T + y), (L + target_x, T + y))

def right(s, y, target_x):
    x0, y0, x1, y1 = bubble(s, L + W + GAP, T + y, "lm", SIDE)
    arrow((x0, T + y), (L + target_x, T + y))

# top
down(["Projects with their own", "folder and account"], 80, 10, "rb", tx=60)
down("Tabs come back after a restart", 560, 56)
down("Split the window", 1245, 58)
down("Usage limits of your plan", 1505, 10, "lb", tx=1522)
# left
left(NEEDS, 126, 48)
left(NEW, 285, 48)
# inside, where it is empty
x0, y0, x1, y1 = bubble(["Pictures", "in prompts"], L + 660, T + 324, "lm")
arrow((x0, T + 324), (L + 602, T + 324))
x0, y0, x1, y1 = bubble(["Tool calls,", "folded"], L + 740, T + 531, "lm")
arrow((x0, T + 531), (L + 572, T + 531))
x0, y0, x1, y1 = bubble(["The time of", "each answer"], L + 1258, T + 500, "rt")
arrow((L + 1232, y1), (L + 1232, T + 594))
x0, y0, x1, y1 = bubble(["Tables, and files", "that open in a tab"], L + 336, T + 687, "rm")
arrow((x1, T + 687), (L + 398, T + 687))
# right; the first arrow goes under To Do's header, and up to its layout button
x0, y0, x1, y1 = bubble(DOCK, L + W + GAP, T + 135, "lm", SIDE)
arrow((x0, T + 135), (L + 1665, T + 135), (L + 1665, T + 80))
right(QUESTION, 285, 1666)
right(TODO, 476, 1666)
right(RUNNING, 686, 1674)
draw_bubbles()
draw_arrows()  # over the bubbles' borders, so that nothing closes them off
small = big.resize((cw, ch), Image.LANCZOS)
img = Image.alpha_composite(img, small)
# No room around it: GitHub has its own. Only the faint edge of the shadow goes.
img = img.crop(img.getchannel("A").point(lambda a: 255 if a > 60 else 0).getbbox())
M = 4  # a little room all round
framed = Image.new("RGBA", (img.width + 2 * M, img.height + 2 * M), (0, 0, 0, 0))
framed.paste(img, (M, M))
img = framed
img.save(out, optimize=True)
print(img.size)
