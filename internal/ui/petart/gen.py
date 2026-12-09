"""Draw busygit's built-in Cat as 32×32 pixel art, scaled ×3 to 96×96 strips.

usage: python3 gen.py [OUT_DIR]   (needs Pillow; default OUT_DIR is this folder)

Writes OUT_DIR/cat/*.png. Frame rates live in its pet.json:
update them there if you change how many frames an animation draws.
"""
import math
import os
import sys
from dataclasses import dataclass, field, replace

from PIL import Image, ImageDraw

S, SCALE = 32, 3
FLOOR = 30  # lowest row a paw may use; row 31 is left for the outline


def hexc(h):
    h = h.lstrip("#")
    return tuple(int(h[i:i + 2], 16) for i in (0, 2, 4)) + (255,)


# ---------------------------------------------------------------- primitives

def ellipse(img, cx, cy, rx, ry, col):
    for y in range(S):
        for x in range(S):
            if ((x + .5 - cx) / rx) ** 2 + ((y + .5 - cy) / ry) ** 2 <= 1:
                img.putpixel((x, y), col)


def px(img, x, y, col):
    if 0 <= x < S and 0 <= y < S:
        img.putpixel((int(x), int(y)), col)


def rect(img, x0, y0, x1, y1, col):
    for y in range(int(y0), int(y1) + 1):
        for x in range(int(x0), int(x1) + 1):
            px(img, x, y, col)


def stroke(img, pts, col, w=2, tip=None, tiplen=2):
    """Thick polyline; the last `tiplen` steps use `tip` (paws, tail tips)."""
    dots = []
    for (x0, y0), (x1, y1) in zip(pts, pts[1:]):
        n = max(1, round(max(abs(x1 - x0), abs(y1 - y0))))
        for i in range(n + (1 if (x1, y1) == pts[-1] else 0)):
            dots.append((x0 + (x1 - x0) * i / n, y0 + (y1 - y0) * i / n))
    for i, (x, y) in enumerate(dots):
        c = tip if tip and i >= len(dots) - tiplen else col
        rect(img, round(x - (w - 1) / 2), round(y), round(x - (w - 1) / 2) + w - 1, round(y), c)
        if w > 1:  # keep diagonal strokes solid
            rect(img, round(x - (w - 1) / 2), round(y - .5), round(x - (w - 1) / 2) + w - 1, round(y - .5), c)


def outline(img, col):
    a = img.getchannel("A").load()
    out = img.copy()
    for y in range(S):
        for x in range(S):
            if a[x, y]:
                continue
            if any(0 <= x + dx < S and 0 <= y + dy < S and a[x + dx, y + dy]
                   for dx, dy in ((1, 0), (-1, 0), (0, 1), (0, -1))):
                out.putpixel((x, y), col)
    return out


# ---------------------------------------------------------------- the rig

@dataclass
class Pose:
    chest: tuple = (18, 21, 6, 4)
    hip: tuple = (10, 21, 6, 4)
    head: tuple = (25, 14)
    # Each leg: (polyline from inside the body down to the paw, near side?)
    legs: list = field(default_factory=list)
    tail: list = field(default_factory=list)
    eyes: str = "open"  # open | closed | happy
    mouth: str = ""  # "" | open | tongue | chew
    ears: str = "up"  # up | back
    dx: int = 0
    dy: int = 0
    behind: list = field(default_factory=list)  # props drawn before outline, under the pet
    front: list = field(default_factory=list)  # props drawn after outline, over the pet
    paw: list | None = None  # a raised near front paw polyline drawn over the head


def shift(pts, dx=0, dy=0):
    return [(x + dx, y + dy) for x, y in pts]


class Species:
    def render(self, p: Pose):
        img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
        for prop in p.behind:
            prop(img)
        for pts, near in p.legs:
            if not near:
                stroke(img, pts, self.far, 2, self.far_paw, 1)
        self.draw_tail(img, p)
        self.draw_body(img, p)
        for pts, near in p.legs:
            if near:
                stroke(img, pts, self.leg, 2, self.paw_col, 1)
        self.draw_head(img, p)
        img = outline(img, self.line)
        if p.paw:
            layer = Image.new("RGBA", (S, S), (0, 0, 0, 0))
            stroke(layer, p.paw, self.leg, 2, self.paw_col, 2)
            img.alpha_composite(outline(layer, self.line))
        for prop in p.front:
            prop(img)
        if p.dx or p.dy:
            moved = Image.new("RGBA", (S, S), (0, 0, 0, 0))
            moved.paste(img, (p.dx, p.dy))
            img = moved
        return img.resize((S * SCALE, S * SCALE), Image.NEAREST)


class Cat(Species):
    line, base, light, dark = hexc("3d2416"), hexc("ec9442"), hexc("fbd9a4"), hexc("c0652a")
    far, far_paw = hexc("c97a36"), hexc("d9b285")
    leg, paw_col = hexc("ec9442"), hexc("fbe6c4")
    pink, eye = hexc("f08a9a"), hexc("2b1a12")

    def draw_tail(self, img, p):
        stroke(img, p.tail, self.base, 2, self.dark, 2)

    def draw_body(self, img, p):
        ellipse(img, *p.hip, self.base)
        ellipse(img, *p.chest, self.base)
        cx, cy, rx, ry = p.chest
        ellipse(img, cx + 1.5, cy + 1.5, rx - 2.5, ry - 2, self.light)
        a = img.getchannel("A").load()
        hx, _, hrx, _ = p.hip
        for x in (round(hx - hrx + 3), round(hx), round(hx + 3), round(cx - 1)):
            top = next((y for y in range(S) if a[x, y]), None)
            if top is not None:
                rect(img, x, top, x, top + 1, self.dark)

    def draw_head(self, img, p):
        hx, hy = p.head
        back = -1 if p.ears == "back" else 0
        img_draw = ImageDraw.Draw(img)
        img_draw.polygon([(hx - 4, hy - 1), (hx - 3 + back * 2, hy - 7 - back * 2), (hx, hy - 3)], fill=self.far)
        img_draw.polygon([(hx, hy - 3), (hx + 2 + back * 2, hy - 7 - back * 2), (hx + 4, hy - 1)], fill=self.base)
        ellipse(img, hx, hy, 5, 4.3, self.base)
        px(img, hx + 2 + back * 2, hy - 4 - back, self.pink)
        ellipse(img, hx + 2.5, hy + 2.2, 2.6, 1.7, self.light)
        rect(img, hx - 1, hy - 4, hx - 1, hy - 3, self.dark)
        rect(img, hx + 1, hy - 4, hx + 1, hy - 3, self.dark)
        rect(img, hx - 4, hy, hx - 3, hy, self.dark)
        self.draw_eyes(img, p.eyes, [(hx, hy), (hx + 3, hy)])
        px(img, hx + 4, hy + 1, self.pink)
        if p.mouth == "open":
            rect(img, hx + 2, hy + 3, hx + 3, hy + 3, self.line)
        elif p.mouth == "tongue":
            px(img, hx + 4, hy + 3, self.pink)
        elif p.mouth == "chew":
            px(img, hx + 3, hy + 3, self.line)

    def draw_eyes(self, img, kind, spots):
        for x, y in spots:
            if kind == "open":
                rect(img, x, y - 1, x, y, self.eye)
            elif kind == "closed":
                rect(img, x - 1, y, x, y, self.eye)
            else:  # happy ^
                px(img, x - 1, y, self.eye)
                px(img, x, y - 1, self.eye)
                px(img, x + 1, y, self.eye)


# ---------------------------------------------------------------- poses

def stand(sp):
    """A standing pose with legs straight under the body."""
    return Pose(legs=leg_set(0, 0, 0, 0), tail=[(5, 19), (3, 17), (2, 14), (2, 11), (3, 9)])


def leg_set(nb, fb, nf, ff, top=22, lift=(0, 0, 0, 0), xs=(9, 6, 20, 17), body_dy=0):
    """Four straight legs. n/f = near/far, b/f = back/front; numbers move the paw sideways."""
    out = []
    for (x, near), d, up in zip(((xs[0], True), (xs[1], False), (xs[2], True), (xs[3], False)), (nb, fb, nf, ff), lift):
        foot = (x + d, FLOOR - up)
        hip = (x, top + body_dy)
        if up:  # bend the knee while the paw swings forward
            out.append(([hip, (x + d * .5 - 1, (hip[1] + foot[1]) / 2), foot], near))
        else:
            out.append(([hip, foot], near))
    return out


def bodyshift(p, dx=0, dy=0):
    """Move body, head and tail together (legs are set separately)."""
    c, h = p.chest, p.hip
    return replace(p, chest=(c[0] + dx, c[1] + dy, c[2], c[3]), hip=(h[0] + dx, h[1] + dy, h[2], h[3]),
                   head=(p.head[0] + dx, p.head[1] + dy), tail=shift(p.tail, dx, dy))


def walk(sp, n=8):
    frames = []
    for i in range(n):
        ph = 2 * math.pi * i / n
        base = stand(sp)
        bob = 1 if i % (n // 2) in (1, 2) else 0
        moves, lifts = [], []
        for phase in (math.pi, 0, 0, math.pi):  # near-back, far-back, near-front, far-front
            moves.append(round(2 * math.sin(ph + phase)))
            lifts.append(1 if math.cos(ph + phase) > .4 else 0)
        p = bodyshift(base, 0, -bob)
        tail = [(x + (round(math.sin(ph)) if j > 1 else 0), y) for j, (x, y) in enumerate(p.tail)]
        top = 22
        p = replace(p, legs=leg_set(*moves, top=top - bob, lift=lifts), tail=tail)
        frames.append(sp.render(p))
    return frames


def run(sp, n=8):
    frames = []
    for i in range(n):
        t = i / n
        s = math.cos(2 * math.pi * (t - .2))  # +1 stretched in flight, -1 gathered; falling reads frames .6→.2
        base = stand(sp)
        lift = round(1.5 + 1.5 * s) if s > 0 else 0
        p = bodyshift(base, 0, -lift - 1)
        c, h = p.chest, p.hip
        p = replace(p, chest=(c[0] + s, c[1], c[2], c[3] - .4), hip=(h[0] - s, h[1] + (s < 0), h[2], h[3] - .4),
                    head=(p.head[0] + round(s), p.head[1] + 1), ears="back")
        top = round(c[1]) + 1
        fx = round(4 * s)
        hy = FLOOR - lift
        back = [((9 - s, top), (9 - fx - 2 * (s > 0), hy - (s > 0))), ((6 - s, top), (6 - fx - 1 - 2 * (s > 0), hy))]
        front = [((20 + s, top), (20 + fx + 1, hy - (s > 0))), ((17 + s, top), (17 + fx, hy))]
        legs = [([back[0][0], back[0][1]], True), ([back[1][0], back[1][1]], False),
                ([front[0][0], front[0][1]], True), ([front[1][0], front[1][1]], False)]
        tx, ty = p.tail[0]
        tail = [(tx, ty), (tx - 2, ty - 1 + round(s)), (tx - 4, ty - 1 + round(1.5 * s)), (tx - 5, ty - 2 + round(2 * s))]
        p = replace(p, legs=legs, tail=tail, mouth="")
        frames.append(sp.render(p))
    return frames


def carry(sp, n=8):
    """Held up by the scruff: hangs upright, legs and tail dangle and sway."""
    frames = []
    for i in range(n):
        sw = math.sin(2 * math.pi * i / n)
        s = round(sw)
        legs = [([(13, 23), (13 + s, FLOOR)], True), ([(10, 23), (10 + s, FLOOR - 1)], False),
                ([(19, 17), (20 + s, 25)], True), ([(16, 17), (17 + s, 24)], False)]
        tail = [(10, 24), (8, 26), (7 + s, 28), (8 + 2 * s, 30)]
        p = Pose(chest=(17.5, 15, 4.6, 5), hip=(13 + .5 * sw, 21, 4.6, 5), head=(21, 8),
                 legs=legs, tail=tail, eyes="open" if i % 4 else "closed",
                 mouth="open")
        frames.append(sp.render(p))
    return frames


def land(sp):
    """Touchdown: squash, rebound, settle."""
    frames = []
    for squash in (3, 2, 0, -1, 0, 0):
        base = stand(sp)
        p = bodyshift(base, 0, squash)
        spread = max(0, squash)
        top = 22 + squash
        p = replace(p, legs=leg_set(-spread, -spread, spread, spread, top=top),
                    eyes="closed" if squash >= 2 else "open")
        frames.append(sp.render(p))
    return frames


def ramp(t, a, b):
    return max(0., min(1., (t - a) / (b - a)))


def stretch(sp, n=24):
    """Cat: play bow stretch with a yawn, front legs reaching forward."""
    frames = []
    for i in range(n):
        t = i / n
        a = ramp(t, 0, .25) - ramp(t, .72, .95)
        a = 3 * a * a - 2 * a ** 3
        base = stand(sp)
        c, h = base.chest, base.hip
        tremble = 1 if (a > .95 and i % 2) else 0
        p = replace(base, chest=(c[0] + a, c[1] + 4 * a, c[2] + a, c[3] - .5 * a),
                    hip=(h[0] - a, h[1] - 1.5 * a, h[2], h[3]), head=(25 + 2 * a, 14 + 6 * a - tremble),
                    tail=[(5, 19 - 1.5 * a), (4, 16 - 2 * a), (3, 13 - 2 * a), (4, 10 - 2 * a), (6, 9 - 2 * a)],
                    eyes="closed" if a > .5 else "open",
                    mouth="open" if .6 < a and .35 < t < .6 else "")
        ftop = round(22 + 3 * a)
        reach = round(6 * a)
        legs = [([(9 - a, 22 - a), (9 - round(a), FLOOR)], True), ([(6 - a, 22 - a), (6 - round(a), FLOOR)], False),
                ([(20, ftop), (21 + reach, FLOOR)], True), ([(17, ftop), (18 + reach, FLOOR)], False)]
        frames.append(sp.render(replace(p, legs=legs)))
    return frames


def head_down(sp, a, dx=0):
    """Neck lowered towards the floor by amount a (0 standing … 1 nose on the ground)."""
    base = stand(sp)
    c = base.chest
    p = replace(base, chest=(c[0], c[1] + 1.5 * a, c[2], c[3]),
                head=(base.head[0] + 1.5 * a, base.head[1] + 11 * a))
    p = bodyshift(p, dx, 0)
    bx = p.tail[0][0]
    return replace(p, tail=[(bx + abs(x - bx), y) for x, y in p.tail])  # curl it over the back to stay in frame


def eat_fish(sp, n=24):
    frames = []

    def fish(left):
        def draw(img):
            if left <= 0:
                return
            gray, belly, line = hexc("7f9fb8"), hexc("c9dbe8"), hexc("2f3f52")
            x0 = 30 - left
            rect(img, x0, 28, 29, 29, gray)
            rect(img, x0, 29, 29, 29, belly)
            rect(img, 30, 27, 30, 30, gray)  # tail fin
            for x in range(x0 - 1, 32):
                px(img, x, 30, line) if x < 31 else None
            rect(img, x0 - 1, 28, x0 - 1, 29, line)
            px(img, 29 if left > 4 else 31, 28, line)  # eye, or the bare tail at the end
            rect(img, x0, 27, 29, 27, line)
        return draw

    for i in range(n):
        t = i / n
        a = ramp(t, 0, .15) - ramp(t, .8, .95)
        bite = ramp(t, .2, .75)
        left = round(6 * (1 - bite))
        p = head_down(sp, a, -3)
        chew = a > .9 and i % 2
        p = replace(p, head=(p.head[0], p.head[1] - chew), mouth="chew" if chew else ("tongue" if t > .85 else ""),
                    eyes="closed" if chew else ("happy" if t > .85 else "open"),
                    legs=leg_set(0, 0, 0, 0, top=22, xs=(6, 3, 17, 14)), behind=[fish(left)])
        frames.append(sp.render(p))
    return frames


def sit(sp):
    """Cat sitting on its haunches, tail wrapped along the floor."""
    return Pose(chest=(16, 21, 4.5, 5.5), hip=(10, 26, 6, 4.5), head=(18, 12),
                legs=[([(10, 25), (8, 28), (13, FLOOR)], True), ([(7, 26), (11, FLOOR)], False),
                      ([(17, 23), (17, FLOOR)], True), ([(15, 23), (15, FLOOR)], False)],
                tail=[(5, 28), (3, 29), (4, 30), (9, 30), (14, 30)])


def groom(sp, n=24):
    frames = []
    for i in range(n):
        t = i / n
        up = ramp(t, 0, .12) - ramp(t, .85, .97)
        p = sit(sp)
        # Lick the paw, then wipe it over the face three times.
        wipe = 0 if t < .3 else round(2 * math.sin(2 * math.pi * (t - .3) * 3 / .55))
        hx, hy = p.head
        tilt = 1 if up > .5 else 0
        paw = None
        legs = p.legs
        if up > 0:
            tip = (round(17 + 4 * up), round(FLOOR - (FLOOR - (hy + 4 - wipe)) * up))
            paw = [(17, 23), (17 + 2 * up, 23 - 2 * up), tip]
            legs = legs[:2] + legs[3:]
        tongue = .12 < t < .3 and i % 2
        p = replace(p, head=(hx, hy + tilt), paw=paw, legs=legs,
                    eyes="closed" if up > .5 else "open", mouth="tongue" if tongue else "")
        frames.append(sp.render(p))
    return frames


def strip(frames):
    out = Image.new("RGBA", (96 * len(frames), 96), (0, 0, 0, 0))
    for i, f in enumerate(frames):
        out.paste(f, (96 * i, 0))
    return out


def main(out):
    jobs = {
        "cat": (Cat(), {"walk": walk, "run": run, "carry": carry, "land": land,
                        "stretch": stretch, "eat-fish": eat_fish, "groom": groom}),
    }
    for name, (sp, anims) in jobs.items():
        os.makedirs(os.path.join(out, name), exist_ok=True)
        for anim, fn in anims.items():
            frames = fn(sp)
            assert all(f.size == (96, 96) for f in frames)
            strip(frames).save(os.path.join(out, name, anim + ".png"), optimize=True)
            print(name, anim, len(frames))


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(os.path.abspath(__file__)))
