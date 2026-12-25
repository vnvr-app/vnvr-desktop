#!/usr/bin/env python3
"""Hand-label counting-line crossings on a test video.

The labels are the ground truth vnvr-ai-eval scores against, so a person
decides every one of them. This tool only makes that quick:

  propose  clip.json tracks.jsonl --out props.json
      Crossings of the clip's line found in a reference run (a large model at a
      high frame rate: vnvr-ai -file v.mp4 -model x -fps 15 -maxside 1280
      -tracks tracks.jsonl). They are proposals, nothing more.
  sheet    clip.json props.json --out sheet.jpg
      One picture per proposal, cut from the frame where it crosses, with the
      line, the box and its path, numbered: mark each right or wrong.
  slit     clip.json --props props.json --out slit.jpg
      A slit-scan: the pixels under the line, one row per video frame, ten
      seconds per column. Every vehicle that crosses leaves a blob; proposals
      are circled and numbered, so a blob with no circle is a miss to add.
  frames   clip.json --t 12.3 [--t 15 ...] --out f.jpg
      Full frames (line drawn) at the given times, to check a blob by eye.
  merge    clip.json props.json review.json
      Writes the reviewed proposals into clip.json "crossings":
      review.json = {"reject": [n, ...], "class": {"n": "car"}, "dir": {"n": "out"},
                     "add": [{"t": 12.3, "class": "motorcycle", "dir": "in", "note": "..."}]}

clip.json: {"video": "pexels/x.mp4", "span": [0, 60], "line": {zone with type "line"}, ...};
video paths are relative to --samples (core/third_party/samples). "in" is the
right-hand side of A->B on the screen, as in package zone.

Needs ffmpeg and Pillow. Test tool only.
"""
import argparse
import json
import os
import subprocess
import sys

from PIL import Image, ImageDraw, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
SAMPLES = os.path.join(HERE, "..", "core", "third_party", "samples")
COLOURS = {"person": (255, 196, 0), "car": (0, 200, 255), "motorcycle": (255, 64, 160), "truck": (140, 255, 90),
           "bus": (255, 120, 40), "bicycle": (180, 140, 255)}
BAND = 0.004  # no side within this distance of the line (frame fraction)


def font(size):
    for f in ("/System/Library/Fonts/Supplemental/Arial.ttf", "/System/Library/Fonts/Helvetica.ttc",
              "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"):
        try:
            return ImageFont.truetype(f, size)
        except OSError:
            pass
    return ImageFont.load_default()


def load(p):
    with open(p) as f:
        return json.load(f)


def video_of(clip, a):
    return os.path.join(a.samples, clip["video"])


def probe(video):
    out = subprocess.check_output(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
                                   "stream=width,height,r_frame_rate", "-of", "csv=p=0", video]).decode().strip()
    w, h, r = out.split(",")[:3]
    n, d = r.split("/")
    return int(w), int(h), float(n) / float(d)


def frames(video, w, h, fps=None, start=0, seconds=0):
    args = ["ffmpeg", "-v", "error"]
    if start:
        args += ["-ss", str(start)]
    args += ["-i", video]
    if seconds:
        args += ["-t", str(seconds)]
    vf = f"scale={w}:{h}"
    if fps:
        vf = f"fps={fps}," + vf
    args += ["-vf", vf, "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    p = subprocess.Popen(args, stdout=subprocess.PIPE)
    size = w * h * 3
    while True:
        buf = p.stdout.read(size)
        if len(buf) < size:
            break
        yield Image.frombytes("RGB", (w, h), buf)
    p.wait()


def side(line, x, y):
    (ax, ay), (bx, by) = [(p["x"], p["y"]) for p in line["points"]]
    dx, dy = bx - ax, by - ay
    l = (dx * dx + dy * dy) ** 0.5
    return (dx * (y - ay) - dy * (x - ax)) / l


def along(line, x, y):
    (ax, ay), (bx, by) = [(p["x"], p["y"]) for p in line["points"]]
    dx, dy = bx - ax, by - ay
    return ((x - ax) * dx + (y - ay) * dy) / (dx * dx + dy * dy)


def tsec(t0, s):
    """Seconds since the first frame, from the RFC 3339 stamps vnvr-ai writes."""
    from datetime import datetime
    return (datetime.fromisoformat(s.replace("Z", "+00:00")) - t0).total_seconds()


def cmd_propose(a):
    from datetime import datetime
    clip = load(a.clip)
    line = clip["line"]
    tracks = {}
    t0 = None
    with open(a.tracks) as f:
        for ln in f:
            fr = json.loads(ln)
            if t0 is None:
                t0 = datetime.fromisoformat(fr["t"].replace("Z", "+00:00"))
            t = tsec(t0, fr["t"])
            for tr in fr["tracks"]:
                if tr.get("lost"):
                    continue
                x1, y1, x2, y2 = tr["box"]
                tracks.setdefault(tr["id"], []).append((t, (x1 + x2) / 2 / fr["w"], y2 / fr["h"], tr["class"],
                                                         tr["box"], fr["w"], fr["h"]))
    lo, hi = clip.get("span", [0, 1e9])
    props = []
    for tid, obs in tracks.items():
        cls = obs[-1][3]
        state, last = 0, None
        for o in obs:
            d = side(line, o[1], o[2])
            s = 1 if d > BAND else -1 if d < -BAND else 0
            if s == 0:
                continue
            if state and s != state and last is not None:
                d0 = side(line, last[1], last[2])
                k = d0 / (d0 - d)
                x, y = last[1] + k * (o[1] - last[1]), last[2] + k * (o[2] - last[2])
                t = last[0] + k * (o[0] - last[0])
                al = along(line, x, y)
                if -0.08 <= al <= 1.08 and lo <= t <= hi:
                    trail = [[round(p[0], 2), round(p[1], 4), round(p[2], 4)] for p in obs if abs(p[0] - t) <= 1.0]
                    props.append({"track": tid, "t": round(t, 2), "class": cls, "dir": "in" if s > 0 else "out",
                                  "along": round(al, 3), "box": o[4], "w": o[5], "h": o[6], "trail": trail})
            state, last = s, o
    # A person crossing on a two-wheeler's crossing is its rider: the
    # motorbike is the crossing (as in package count).
    bikes = [p for p in props if p["class"] in ("motorcycle", "bicycle")]
    riders = [p for p in props if p["class"] == "person" and any(
        abs(b["t"] - p["t"]) <= 0.6 and abs(b["along"] - p["along"]) <= 0.08 and b["dir"] == p["dir"] for b in bikes)]
    props = [p for p in props if p not in riders]
    props.sort(key=lambda p: p["t"])
    for i, p in enumerate(props):
        p["n"] = i + 1
    with open(a.out, "w") as f:
        json.dump(props, f, indent=0)
    by = {}
    for p in props:
        by[(p["class"], p["dir"])] = by.get((p["class"], p["dir"]), 0) + 1
    print(f"{a.out}: {len(props)} proposals {sorted(by.items())}, {len(riders)} riders left out")


def draw_line(d, line, w, h, ox=0, oy=0, s=1.0, width=2):
    (ax, ay), (bx, by) = [(p["x"] * w, p["y"] * h) for p in line["points"]]
    d.line([((ax - ox) * s, (ay - oy) * s), ((bx - ox) * s, (by - oy) * s)], fill=(255, 40, 40), width=width)


def cmd_sheet(a):
    clip = load(a.clip)
    props = load(a.props)
    if a.only:
        keep = {int(x) for x in a.only.split(",")}
        props = [p for p in props if p["n"] in keep]
    video = video_of(clip, a)
    vw, vh, _ = probe(video)
    want = {}
    for p in props:
        want.setdefault(round(p["t"] * a.fps), []).append(p)
    cell, cols = a.cell, a.cols
    f = font(14)
    tiles = {}
    last = max(want) if want else 0
    for k, img in enumerate(frames(video, vw, vh, fps=a.fps)):
        if k > last:
            break
        for p in want.get(k, []):
            sx, sy = vw / p["w"], vh / p["h"]
            x1, y1, x2, y2 = [v * s for v, s in zip(p["box"], (sx, sy, sx, sy))]
            side_ = max(x2 - x1, y2 - y1) * 1.6 + 40
            cx, cy = (x1 + x2) / 2, (y1 + y2) / 2
            ox, oy = cx - side_ / 2, cy - side_ / 2
            crop = img.crop((int(ox), int(oy), int(ox + side_), int(oy + side_)))
            s = cell / side_
            crop = crop.resize((cell, cell))
            d = ImageDraw.Draw(crop)
            draw_line(d, clip["line"], vw, vh, ox, oy, s)
            d.rectangle([(x1 - ox) * s, (y1 - oy) * s, (x2 - ox) * s, (y2 - oy) * s], outline=(255, 255, 0), width=1)
            pts = [((tx * vw - ox) * s, (ty * vh - oy) * s) for _, tx, ty in p["trail"]]
            if len(pts) > 1:
                d.line(pts, fill=(0, 255, 0), width=2)
                d.ellipse([pts[-1][0] - 4, pts[-1][1] - 4, pts[-1][0] + 4, pts[-1][1] + 4], fill=(0, 255, 0))
            tiles[p["n"]] = crop
    ns = [p["n"] for p in props]
    rows = (len(ns) + cols - 1) // cols
    sheet = Image.new("RGB", (cols * cell, rows * (cell + 20)), (20, 20, 20))
    d = ImageDraw.Draw(sheet)
    for j, p in enumerate(props):
        x, y = (j % cols) * cell, (j // cols) * (cell + 20)
        if p["n"] in tiles:
            sheet.paste(tiles[p["n"]], (x, y))
        d.text((x + 3, y + cell + 2), f"{p['n']} {p['class'][:5]} {p['dir']} {p['t']:.1f}",
               fill=COLOURS.get(p["class"], (255, 255, 255)), font=f)
    sheet.save(a.out, quality=85)
    print(f"{a.out}: {len(props)} tiles")


def line_samples(line, w, h, n):
    (ax, ay), (bx, by) = [(p["x"] * w, p["y"] * h) for p in line["points"]]
    return [(ax + (bx - ax) * i / (n - 1), ay + (by - ay) * i / (n - 1)) for i in range(n)]


def cmd_slit(a):
    clip = load(a.clip)
    video = video_of(clip, a)
    vw, vh, vfps = probe(video)
    fps = a.fps or vfps
    lo, hi = clip.get("span", [0, 0])
    pts = line_samples(clip["line"], vw, vh, a.n)
    rows = []
    for img in frames(video, vw, vh, fps=fps, start=lo, seconds=(hi - lo) if hi else 0):
        px = img.load()
        rows.append([px[min(vw - 1, max(0, int(x))), min(vh - 1, max(0, int(y)))] for x, y in pts])
    per = int(round(a.col * fps))
    ncol = (len(rows) + per - 1) // per
    gap = 46
    sheet = Image.new("RGB", (ncol * (a.n + gap), per * a.zoom + 20), (30, 30, 30))
    sp = sheet.load()
    for i, r in enumerate(rows):
        c, k = divmod(i, per)
        for z in range(a.zoom):
            y = 20 + k * a.zoom + z
            for x, col in enumerate(r):
                sp[c * (a.n + gap) + gap + x, y] = col
    d = ImageDraw.Draw(sheet)
    f = font(13)
    for c in range(ncol):
        x0 = c * (a.n + gap) + gap
        d.text((x0, 2), f"{lo + c * a.col:.0f}-{lo + (c + 1) * a.col:.0f}s  A→B", fill=(255, 255, 255), font=f)
        for s in range(int(a.col) + 1):
            y = 20 + int(s * fps) * a.zoom
            d.line([(x0 - 8, y), (x0 - 1, y)], fill=(255, 255, 255))
            d.text((x0 - gap + 2, y - 7), f"{lo + c * a.col + s:.0f}", fill=(200, 200, 200), font=f)
    marks = []
    if a.props:
        marks += [(p["t"], p["along"], p["class"], str(p["n"]), p["dir"]) for p in load(a.props)]
    if a.labels:
        marks += [(c["t"], c.get("along", -0.02), c["class"], "L", c["dir"]) for c in clip.get("crossings", [])]
    for t, al, cls, txt, dr in marks:
        i = (t - lo) * fps
        c, k = divmod(int(i), per)
        x = c * (a.n + gap) + gap + al * (a.n - 1)
        y = 20 + (i - c * per) * a.zoom
        col = COLOURS.get(cls, (255, 255, 255))
        d.ellipse([x - 7, y - 7, x + 7, y + 7], outline=col, width=2)
        d.text((x + 8, y - 7), txt + ("v" if dr == "in" else "^"), fill=col, font=f)
    sheet.save(a.out, quality=85)
    print(f"{a.out}: {len(rows)} frames, {ncol} columns of {a.col}s")


def cmd_frames(a):
    clip = load(a.clip)
    video = video_of(clip, a)
    vw, vh, _ = probe(video)
    ims = []
    f = font(20)
    for t in a.t:
        raw = subprocess.check_output(["ffmpeg", "-v", "error", "-ss", f"{t:.3f}", "-i", video, "-frames:v", "1",
                                       "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"])
        img = Image.frombytes("RGB", (vw, vh), raw[: vw * vh * 3])
        d = ImageDraw.Draw(img)
        draw_line(d, clip["line"], vw, vh, width=3)
        d.text((8, 8), f"t={t}", fill=(255, 255, 0), font=f)
        if a.crop:
            x1, y1, x2, y2 = [float(v) for v in a.crop.split(",")]
            img = img.crop((int(x1 * vw), int(y1 * vh), int(x2 * vw), int(y2 * vh)))
        img.thumbnail((a.size, a.size))
        ims.append(img)
    cols = min(a.cols, len(ims))
    W, H = ims[0].width, ims[0].height
    sheet = Image.new("RGB", (cols * W, ((len(ims) + cols - 1) // cols) * H))
    for i, im in enumerate(ims):
        sheet.paste(im, ((i % cols) * W, (i // cols) * H))
    sheet.save(a.out, quality=85)
    print(a.out)


def cmd_merge(a):
    clip = load(a.clip)
    props = load(a.props)
    rv = load(a.review)
    rej = set(rv.get("reject", []))
    out = []
    for p in props:
        if p["n"] in rej:
            continue
        out.append({"t": p["t"], "class": rv.get("class", {}).get(str(p["n"]), p["class"]),
                    "dir": rv.get("dir", {}).get(str(p["n"]), p["dir"]), "along": p["along"]})
    for x in rv.get("add", []):
        out.append({k: x[k] for k in ("t", "class", "dir", "along") if k in x})
    out.sort(key=lambda c: c["t"])
    clip["crossings"] = out
    by = {}
    for c in out:
        by[(c["class"], c["dir"])] = by.get((c["class"], c["dir"]), 0) + 1
    clip["review"] = {"proposals": len(props), "rejected": len(rej), "relabelled": len(rv.get("class", {})) + len(rv.get("dir", {})),
                      "added": len(rv.get("add", []))}
    with open(a.clip, "w") as f:
        json.dump(clip, f, indent=1, ensure_ascii=False)
        f.write("\n")
    print(f"{a.clip}: {len(out)} crossings {sorted(by.items())}")


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--samples", default=SAMPLES)
    sub = p.add_subparsers(dest="cmd", required=True)
    s = sub.add_parser("propose")
    s.add_argument("clip"); s.add_argument("tracks"); s.add_argument("--out", required=True)
    s = sub.add_parser("sheet")
    s.add_argument("clip"); s.add_argument("props"); s.add_argument("--out", required=True)
    s.add_argument("--fps", type=float, default=15); s.add_argument("--cell", type=int, default=150)
    s.add_argument("--cols", type=int, default=10); s.add_argument("--only")
    s = sub.add_parser("slit")
    s.add_argument("clip"); s.add_argument("--props"); s.add_argument("--labels", action="store_true")
    s.add_argument("--out", required=True); s.add_argument("--fps", type=float, default=0)
    s.add_argument("--n", type=int, default=300); s.add_argument("--col", type=float, default=10)
    s.add_argument("--zoom", type=int, default=2)
    s = sub.add_parser("frames")
    s.add_argument("clip"); s.add_argument("--t", type=float, action="append", required=True)
    s.add_argument("--out", required=True); s.add_argument("--crop"); s.add_argument("--size", type=int, default=640)
    s.add_argument("--cols", type=int, default=4)
    s = sub.add_parser("merge")
    s.add_argument("clip"); s.add_argument("props"); s.add_argument("review")
    a = p.parse_args()
    {"propose": cmd_propose, "sheet": cmd_sheet, "slit": cmd_slit, "frames": cmd_frames, "merge": cmd_merge}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())
