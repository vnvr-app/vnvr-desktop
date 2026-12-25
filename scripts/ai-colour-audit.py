#!/usr/bin/env python3
"""Check vnvr-ai's colour names by eye.

  vnvr-ai -file v.mp4 -fps 10 -out thumbs/ > events.jsonl
  python3 scripts/ai-colour-audit.py sheet events.jsonl thumbs/ --out sheet --n 60 [--seed 1] [--classes car,bus,truck]
  python3 scripts/ai-colour-audit.py score sheet.csv [events.jsonl ...]

sheet: picks n random finished objects (the "object" lines, each with the thumb
cut from its best frame), draws them numbered on sheet-N.jpg pages (30 per
page) with the predicted colours, and writes sheet.csv with an empty "truth"
column. A person fills "truth" by looking at the pages: the colour a person
would say ("white", "black", "grey", "red", "orange", "yellow", "green",
"blue", "brown", "purple"; "white|grey" when either is fair, e.g. a pale car
in shade; a person "white/black" for top/bottom; "skip" when the crop is not
one object or cannot be judged; "*" for a part that cannot be seen, such
as a rider's trousers).

score: compares the predictions with "truth". With events files, the
predictions are taken from them instead (by video and key), so a changed
algorithm can be scored on the same hand-made truth.

Needs Pillow. Test tool only.
"""
import argparse
import csv
import json
import os
import random
import sys

from PIL import Image, ImageDraw, ImageFont

CELL, LABEL, COLS, PER_PAGE = 200, 34, 6, 30
VEHICLES = {"car", "bus", "truck"}
TWO = {"motorcycle", "motorbike", "bicycle"}


def font(size):
    for f in ("/System/Library/Fonts/Supplemental/Arial.ttf", "/Library/Fonts/Arial.ttf",
              "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"):
        if os.path.exists(f):
            return ImageFont.truetype(f, size)
    return ImageFont.load_default()


def objects(path):
    with open(path) as f:
        for line in f:
            m = json.loads(line)
            if m.get("type") == "object":
                yield m


def predicted(m):
    c = m.get("color", "")
    if m.get("color2"):
        c += "/" + m["color2"]
    return c


def sheet(a):
    video = os.path.splitext(os.path.basename(a.events))[0]
    objs = [m for m in objects(a.events) if os.path.exists(os.path.join(a.thumbs, f"{m['key']}-object.jpg"))]
    if a.classes:
        keep = set(a.classes.split(","))
        objs = [m for m in objs if m["class"] in keep]
    random.Random(a.seed).shuffle(objs)
    objs = objs[: a.n]
    objs.sort(key=lambda m: m["key"])
    rows = []
    f = font(14)
    for p in range(0, len(objs), PER_PAGE):
        page = objs[p: p + PER_PAGE]
        rws = (len(page) + COLS - 1) // COLS
        img = Image.new("RGB", (COLS * CELL, rws * (CELL + LABEL)), (255, 255, 255))
        d = ImageDraw.Draw(img)
        for i, m in enumerate(page):
            n = p + i + 1
            th = Image.open(os.path.join(a.thumbs, f"{m['key']}-object.jpg")).convert("RGB")
            r = min((CELL - 8) / th.width, (CELL - 8) / th.height)
            th = th.resize((max(1, round(th.width * r)), max(1, round(th.height * r))), Image.LANCZOS)
            x, y = (i % COLS) * CELL, (i // COLS) * (CELL + LABEL)
            img.paste(th, (x + (CELL - th.width) // 2, y + (CELL - th.height) // 2))
            d.text((x + 4, y + CELL + 1), f"#{n} {m['class']}", fill=(0, 0, 0), font=f)
            d.text((x + 4, y + CELL + 17), f"{predicted(m)} ({m.get('confidence', '')})", fill=(180, 0, 0), font=f)
            rows.append({"n": n, "video": video, "key": m["key"], "class": m["class"], "predicted": predicted(m),
                         "confidence": m.get("confidence", ""), "truth": ""})
        img.save(f"{a.out}-{p // PER_PAGE + 1}.jpg", quality=90)
    with open(a.out + ".csv", "w", newline="") as fh:
        w = csv.DictWriter(fh, fieldnames=list(rows[0].keys()) if rows else ["n"])
        w.writeheader()
        w.writerows(rows)
    print(f"{len(rows)} objects, {(len(rows) + PER_PAGE - 1) // PER_PAGE} pages")


def match(p, t):
    """p "white" or "white/black"; t the same, each part may list the
    colours a person could fairly say ("white|grey")."""
    pp, tt = p.split("/"), t.split("/")
    return len(pp) == len(tt) and all(b == "*" or a in b.split("|") for a, b in zip(pp, tt))


def group(cls):
    if cls in VEHICLES:
        return "car/bus/truck"
    if cls in TWO:
        return "two-wheeler"
    return cls


def score(a):
    pred = {}
    for e in a.events or []:
        video = os.path.splitext(os.path.basename(e))[0]
        for m in objects(e):
            pred[(video, str(m["key"]))] = (predicted(m), m.get("confidence", ""))
    tot = {}
    wrong = []
    for path in a.csv:
        with open(path) as fh:
            for r in csv.DictReader(fh):
                t = r["truth"].strip()
                if not t or t == "skip":
                    continue
                p, conf = r["predicted"], r["confidence"]
                if pred:
                    p, conf = pred.get((r["video"], r["key"]), ("", ""))
                g = group(r["class"])

                def add(key, ok):
                    st = tot.setdefault((key, conf), [0, 0])
                    st[0] += ok
                    st[1] += 1

                add(g, match(p, t))
                if "/" in t:
                    # A person: upper and lower clothes are also judged apart.
                    pp = (p.split("/") + [""])[:2]
                    for part, pv, tv in zip(("upper", "lower"), pp, t.split("/")):
                        if tv != "*":
                            add(f"{g} {part}", match(pv, tv))
                if not match(p, t):
                    wrong.append((r["video"], r["n"], r["class"], p, t))
    groups = sorted({g for g, _ in tot})
    print(f"{'group':24} {'conf':7} {'right':>5} {'of':>4} {'%':>6}")
    for g in groups:
        ra, na = 0, 0
        for conf in ("high", "medium", "low", ""):
            if (g, conf) in tot:
                r, n = tot[(g, conf)]
                ra, na = ra + r, na + n
                print(f"{g:24} {conf or '-':7} {r:5} {n:4} {100 * r / n:6.1f}")
        print(f"{g:24} {'all':7} {ra:5} {na:4} {100 * ra / na:6.1f}")
    if a.wrong:
        for w in wrong:
            print("wrong:", *w)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    s = sub.add_parser("sheet")
    s.add_argument("events")
    s.add_argument("thumbs")
    s.add_argument("--out", required=True)
    s.add_argument("--n", type=int, default=60)
    s.add_argument("--seed", type=int, default=1)
    s.add_argument("--classes", default="")
    s.set_defaults(fn=sheet)
    c = sub.add_parser("score")
    c.add_argument("csv", nargs="+")
    c.add_argument("--events", nargs="*")
    c.add_argument("--wrong", action="store_true")
    c.set_defaults(fn=score)
    a = ap.parse_args()
    a.fn(a)


if __name__ == "__main__":
    sys.exit(main())
