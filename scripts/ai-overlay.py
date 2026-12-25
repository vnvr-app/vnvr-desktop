#!/usr/bin/env python3
"""Draw what vnvr-ai saw on a test video, to check counting by eye.

  vnvr-ai -file v.mp4 -fps 10 -filter f.json -tracks t.jsonl > events.jsonl
  python3 scripts/ai-overlay.py video v.mp4 t.jsonl --filter f.json --fps 10 --out v-ai.mp4 [--start 60 --seconds 60]
  python3 scripts/ai-overlay.py audit v.mp4 t.jsonl --fps 10 --out audit.jpg [--n 48 --seed 1]

With hand labels (core/internal/ai/eval/testdata/<clip>.json, see
scripts/ai-label.py) and the sidecar's events, both mark right and wrong:

  ... video ... --truth clip.json --events events.jsonl
  ... audit ... --truth clip.json --events events.jsonl

video then also shows, at the counting line, every labelled crossing (green:
counted, red: missed), flashes each counted crossing at the time it crossed
(green: right, orange: wrong class, red: not in the labels), and keeps a
running "labels / counted" table. audit then shows every crossing in the
labelled span (not a random sample): counted ones with a coloured frame and
mark, and a second block of the missed ones cut from the line.

video: every frame with boxes (colour by class), "#id class score", the counting
lines with an arrow towards "in", running in/out/pass per class, and a banner
while the camera moves. audit: a grid of random finished objects, each cut
from the frame where its box was largest, labelled with the class vnvr-ai gave
it, for a person to mark right or wrong.

Needs ffmpeg and Pillow. Test tool only: the pictures are not event pictures.
"""
import argparse
import json
import random
import subprocess
import sys

from PIL import Image, ImageDraw, ImageFont

COLOURS = {
    "person": (255, 196, 0), "car": (0, 200, 255), "motorcycle": (255, 64, 160),
    "motorbike": (255, 64, 160), "truck": (140, 255, 90), "bus": (255, 120, 40), "bicycle": (180, 140, 255),
}
OUT_W = 1280


def font(size):
    for f in ("/System/Library/Fonts/Supplemental/Arial Unicode.ttf", "/System/Library/Fonts/Supplemental/Arial.ttf", "/System/Library/Fonts/Helvetica.ttc",
              "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"):
        try:
            return ImageFont.truetype(f, size)
        except OSError:
            pass
    return ImageFont.load_default()


def load_frames(path):
    with open(path) as f:
        return [json.loads(line) for line in f]


def probe(video):
    out = subprocess.check_output(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
                                   "stream=width,height", "-of", "csv=p=0", video]).decode().strip()
    w, h = out.split(",")[:2]
    return int(w), int(h)


def read_frames(video, fps, w, h, start, seconds):
    args = ["ffmpeg", "-v", "error"]
    if start:
        args += ["-ss", str(start)]
    args += ["-i", video]
    if seconds:
        args += ["-t", str(seconds)]
    args += ["-vf", f"fps={fps},scale={w}:{h}", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    p = subprocess.Popen(args, stdout=subprocess.PIPE)
    size = w * h * 3
    while True:
        buf = p.stdout.read(size)
        if len(buf) < size:
            break
        yield Image.frombytes("RGB", (w, h), buf)
    p.wait()


def draw_lines(d, lines, w, h, f):
    for l in lines:
        (ax, ay), (bx, by) = [(p["x"] * w, p["y"] * h) for p in l["points"]]
        d.line([(ax, ay), (bx, by)], fill=(255, 40, 40), width=4)
        # Arrow towards "in": the right-hand side of A->B on the screen.
        mx, my = (ax + bx) / 2, (ay + by) / 2
        dx, dy = bx - ax, by - ay
        n = (dx * dx + dy * dy) ** 0.5 or 1
        nx, ny = -dy / n, dx / n
        tip = (mx + nx * 40, my + ny * 40)
        d.line([(mx, my), tip], fill=(255, 40, 40), width=4)
        d.polygon([tip, (tip[0] - nx * 14 + ny * 9, tip[1] - ny * 14 - nx * 9),
                   (tip[0] - nx * 14 - ny * 9, tip[1] - ny * 14 + nx * 9)], fill=(255, 40, 40))
        d.text((tip[0] + 6, tip[1] - 10), "Vào", fill=(255, 40, 40), font=f)
        d.text((ax + 4, ay - 26), l.get("name") or l["id"], fill=(255, 40, 40), font=f)


GROUPS = {"car": "car", "truck": "car", "bus": "car", "motorcycle": "motorcycle", "motorbike": "motorcycle",
          "bicycle": "motorcycle", "person": "person"}
GROUP_VI = {"car": "ô tô", "motorcycle": "xe máy", "person": "người"}
DIR_VI = {"in": "vào", "out": "ra"}
OK, WRONG, BAD = (60, 220, 90), (255, 160, 0), (255, 40, 40)


def media_seconds(ts):
    # vnvr-ai -file times are on a media clock that starts 2026-01-01T00:00:00Z.
    hms = ts.split("T")[1].rstrip("Z")
    h, m, sec = hms.split(":")
    return int(h) * 3600 + int(m) * 60 + float(sec)


def judge(truth_path, events_path, tol=1.0):
    """Matches labelled and counted crossings the way package eval does:
    same direction and class group, nearest time within tol, each used once.
    Counted crossings outside the labelled span (with tol) are left out.
    Returns (labels, counted): labels get "ok"; counted get "mark" =
    ok / wrong (a label of another class matches, ignoring class) / extra."""
    clip = json.load(open(truth_path))
    s0, s1 = clip["span"]
    labels = [dict(x, group=GROUPS.get(x["class"], x["class"]), ok=False) for x in clip["crossings"]]
    counted = []
    with open(events_path) as f:
        for line in f:
            e = json.loads(line)
            if e.get("type") != "object":
                continue
            for c in e.get("crossings") or []:
                t = media_seconds(c["at"])
                if s0 - tol <= t <= s1 + tol:
                    counted.append({"t": t, "class": e["class"], "group": GROUPS.get(e["class"], e["class"]),
                                    "dir": c["dir"], "key": e["key"], "mark": "extra"})
    counted.sort(key=lambda c: c["t"])

    def match(same_class):
        pairs = []
        for i, c in enumerate(counted):
            for j, l in enumerate(labels):
                if c["dir"] == l["dir"] and abs(c["t"] - l["t"]) <= tol and (not same_class or c["group"] == l["group"]):
                    pairs.append((abs(c["t"] - l["t"]), i, j))
        for _, i, j in sorted(pairs):
            if counted[i]["mark"] == "extra" and not labels[j]["ok"]:
                counted[i]["mark"] = "ok" if same_class else "wrong"
                labels[j]["ok"] = True
                counted[i]["label"] = labels[j]
    match(True)
    match(False)
    # A wrong-class match is still a miss for that label's class.
    for c in counted:
        if c["mark"] == "wrong":
            c["label"]["ok"] = False
            c["label"]["wrongly"] = c["group"]
    return clip, labels, counted


def line_point(line, along, w, h):
    (ax, ay), (bx, by) = [(p["x"] * w, p["y"] * h) for p in line["points"]]
    return ax + (bx - ax) * along, ay + (by - ay) * along


def draw_truth(d, clip, labels, counted, ticker, t, w, h, f):
    # Each labelled crossing, for half a second at the line: green counted, red missed.
    for l in labels:
        if 0 <= t - l["t"] <= 0.5:
            x, y = line_point(clip["line"], l.get("along", 0.5), w, h)
            col = OK if l["ok"] else BAD
            d.ellipse([x - 16, y - 16, x + 16, y + 16], outline=col, width=5)
            if not l["ok"]:
                txt = "THIẾU " + GROUP_VI.get(l["group"], l["group"])
                if l.get("wrongly"):
                    txt = "SAI LỚP: là " + GROUP_VI.get(l["group"], l["group"])
                d.rectangle([x - 4, y + 18, x + d.textlength(txt, font=f) + 4, y + 40], fill=(0, 0, 0))
                d.text((x, y + 20), txt, fill=col, font=f)
    # Running table: labels / counted (right class) so far, per group and direction.
    s0, s1 = clip["span"]
    groups = [g for g in ("car", "motorcycle", "person") if any(l["group"] == g for l in labels)]
    d.rectangle([w - 390, 10, w - 10, 64 + 24 * len(groups)], fill=(0, 0, 0))
    d.text((w - 380, 14), f"nhãn tay / máy đếm  (đoạn {s0:g}–{s1:g} s)", fill=(255, 255, 255), font=f)
    d.text((w - 380, 36), "              vào         ra", fill=(200, 200, 200), font=f)
    for j, g in enumerate(groups):
        cells = []
        for dr in ("in", "out"):
            nl = sum(1 for l in labels if l["group"] == g and l["dir"] == dr and l["t"] <= t)
            nc = sum(1 for c in counted if c["group"] == g and c["dir"] == dr and c["t"] <= t)
            cells.append(f"{nl:>3} / {nc:<3}")
        d.text((w - 380, 60 + 24 * j), f"{GROUP_VI[g]:<8} {cells[0]}   {cells[1]}", fill=COLOURS.get(g, (255, 255, 255)), font=f)
    # Ticker: the last few mistakes and labels.
    recent = [x for x in ticker if x[0] <= t][-4:]
    for j, (tt, kind, x) in enumerate(reversed(recent)):
        if kind == "label":
            ok = x["ok"]
            txt = f"{tt:5.1f}s  {'✓ đếm đúng' if ok else ('✗ sai lớp' if x.get('wrongly') else '✗ THIẾU')}  {GROUP_VI.get(x['group'], x['group'])} {DIR_VI.get(x['dir'], x['dir'])}"
            col = OK if ok else BAD
        else:
            txt = f"{tt:5.1f}s  {'✗ THỪA' if x['mark'] == 'extra' else '✗ sai lớp'}  máy: {GROUP_VI.get(x['group'], x['group'])} {DIR_VI.get(x['dir'], x['dir'])}"
            col = BAD if x["mark"] == "extra" else WRONG
        y = h - 70 - 24 * j
        d.rectangle([10, y - 2, 20 + d.textlength(txt, font=f), y + 21], fill=(0, 0, 0))
        d.text((15, y), txt, fill=col, font=f)


def cmd_video(a):
    frames = load_frames(a.tracks)
    lines = []
    if a.filter:
        lines = [z for z in json.load(open(a.filter)).get("zones", []) if z.get("type") == "line"]
    truth = None
    if a.truth:
        clip, labels, counted = judge(a.truth, a.events)
        truth = clip
        lines = [clip["line"]]
        cross_at = {}  # track id -> [(frame, mark)]
        for c in counted:
            cross_at.setdefault(c["key"], []).append((round(c["t"] * a.fps), c["mark"]))
        ticker = sorted([(l["t"], "label", l) for l in labels] + [(c["t"], "count", c) for c in counted if c["mark"] != "ok"],
                        key=lambda x: x[0])
    vw, vh = probe(a.video)
    w, h = OUT_W, round(vh * OUT_W / vw / 2) * 2
    if vh > vw:  # portrait: keep it readable
        h = OUT_W
        w = round(vw * OUT_W / vh / 2) * 2
    skip = round((a.start or 0) * a.fps)
    f_small, f_big = font(16), font(22)
    counts, flash = {}, {}
    # Counts before the clip starts still count.
    for fr in frames[:skip]:
        for o in fr.get("objects") or []:
            c = counts.setdefault(o["class"], {"in": 0, "out": 0, "pass": 0})
            c[o.get("dir", "pass")] += 1
    enc = subprocess.Popen(["ffmpeg", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{w}x{h}",
                            "-r", str(a.fps), "-i", "pipe:0", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "23", a.out],
                           stdin=subprocess.PIPE)
    n = 0
    for i, img in enumerate(read_frames(a.video, a.fps, w, h, a.start, a.seconds)):
        k = skip + i
        if k >= len(frames):
            break
        fr = frames[k]
        sx, sy = w / fr["w"], h / fr["h"]
        d = ImageDraw.Draw(img)
        draw_lines(d, lines, w, h, f_big)
        for t in fr["tracks"]:
            x1, y1, x2, y2 = t["box"]
            col = (128, 128, 128) if t.get("lost") else COLOURS.get(t["class"], (255, 255, 255))
            if truth is None and flash.get(t["id"], -1) >= k:
                col = (255, 40, 40)
            mark = None
            if truth is not None:
                for fk, m in cross_at.get(t["id"], []):
                    if fk <= k <= fk + a.fps // 2:
                        mark = m
            if mark:
                col = {"ok": OK, "wrong": WRONG, "extra": BAD}[mark]
                d.rectangle([x1 * sx - 3, y1 * sy - 3, x2 * sx + 3, y2 * sy + 3], outline=col, width=3)
            d.rectangle([x1 * sx, y1 * sy, x2 * sx, y2 * sy], outline=col, width=3)
            label = f"#{t['id']} {t['class']} {t['score']:.2f}"
            tw = d.textlength(label, font=f_small)
            d.rectangle([x1 * sx, y1 * sy - 20, x1 * sx + tw + 6, y1 * sy], fill=col)
            d.text((x1 * sx + 3, y1 * sy - 19), label, fill=(0, 0, 0), font=f_small)
        for o in fr.get("objects") or []:
            c = counts.setdefault(o["class"], {"in": 0, "out": 0, "pass": 0})
            c[o.get("dir", "pass")] += 1
            if o.get("dir") in ("in", "out"):
                flash[o["key"]] = k + a.fps // 2
        t = k / a.fps
        if truth is not None:
            draw_truth(d, truth, labels, counted, ticker, t, w, h, f_small)
        # Counter panel.
        rows = [] if truth is not None else sorted(counts.items(), key=lambda kv: -sum(kv[1].values()))
        if rows:
            ph = 34 + 26 * len(rows)
            d.rectangle([w - 330, 10, w - 10, 10 + ph], fill=(0, 0, 0))
            d.text((w - 320, 16), "lớp         Vào   Ra   Qua", fill=(255, 255, 255), font=f_small)
        for j, (cls, c) in enumerate(rows):
            d.text((w - 320, 42 + 26 * j), f"{cls:<11} {c['in']:>4} {c['out']:>4} {c['pass']:>5}",
                   fill=COLOURS.get(cls, (255, 255, 255)), font=f_small)
        d.rectangle([10, h - 40, 330, h - 10], fill=(0, 0, 0))
        d.text((18, h - 36), f"t={t:6.1f}s  khung {k}  track {len(fr['tracks'])}", fill=(255, 255, 255), font=f_small)
        if fr.get("cameraMoved"):
            d.rectangle([w // 2 - 180, 14, w // 2 + 180, 50], fill=(200, 0, 0))
            d.text((w // 2 - 170, 18), "CAMERA DI CHUYỂN: tạm dừng đếm", fill=(255, 255, 255), font=f_big)
        enc.stdin.write(img.tobytes())
        n += 1
    enc.stdin.close()
    enc.wait()
    print(f"{a.out}: {n} frames, totals {json.dumps(counts)}")


def grab(video, t, vw, vh):
    raw = subprocess.check_output(["ffmpeg", "-v", "error", "-ss", f"{t:.3f}", "-i", video, "-frames:v", "1",
                                   "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"])
    return Image.frombytes("RGB", (vw, vh), raw[: vw * vh * 3])


def cmd_audit_truth(a):
    """Every crossing in the labelled span, marked right or wrong from the labels."""
    clip, labels, counted = judge(a.truth, a.events)
    frames = load_frames(a.tracks)
    keys = {c["key"] for c in counted}
    best = {}
    for k, fr in enumerate(frames):
        for t in fr["tracks"]:
            if t["id"] not in keys or t.get("lost"):
                continue
            x1, y1, x2, y2 = t["box"]
            area = (x2 - x1) * (y2 - y1)
            if area > best.get(t["id"], (0,))[0]:
                best[t["id"]] = (area, k, t["box"], fr["w"], fr["h"])
    vw, vh = probe(a.video)
    items = []
    for c in counted:
        if c["key"] in best:
            items.append(("count", c))
    missed = [l for l in labels if not l["ok"]]
    cell, cols = 160, 10
    f = font(13)
    fb = font(20)
    nrow = lambda n: (n + cols - 1) // cols
    head = 40
    hgt = head + nrow(len(items)) * (cell + 22) + head + nrow(len(missed)) * (cell + 22)
    sheet = Image.new("RGB", (cols * cell, hgt), (20, 20, 20))
    d = ImageDraw.Draw(sheet)
    nok = sum(c["mark"] == "ok" for c in counted)
    nwr = sum(c["mark"] == "wrong" for c in counted)
    nex = sum(c["mark"] == "extra" for c in counted)
    d.text((8, 8), f"{clip['clip']}: máy đếm {len(counted)} lần qua đường kẻ — đúng {nok}, sai lớp {nwr}, thừa {nex}",
           fill=(255, 255, 255), font=fb)
    key = []
    for j, (_, c) in enumerate(items):
        _, k, (x1, y1, x2, y2), fw, fh = best[c["key"]]
        img = grab(a.video, k / a.fps, vw, vh)
        sx, sy = vw / fw, vh / fh
        pad = 0.15 * max(x2 - x1, y2 - y1)
        crop = img.crop((max(0, (x1 - pad) * sx), max(0, (y1 - pad) * sy), min(vw, (x2 + pad) * sx), min(vh, (y2 + pad) * sy)))
        crop.thumbnail((cell - 8, cell - 8))
        cx, cy = (j % cols) * cell, head + (j // cols) * (cell + 22)
        col = {"ok": OK, "wrong": WRONG, "extra": BAD}[c["mark"]]
        d.rectangle([cx + 1, cy + 1, cx + cell - 2, cy + cell - 2], outline=col, width=3)
        sheet.paste(crop, (cx + (cell - crop.width) // 2, cy + (cell - crop.height) // 2))
        mk = {"ok": "✓", "wrong": "✗lớp", "extra": "✗thừa"}[c["mark"]]
        d.text((cx + 4, cy + cell + 2), f"{j + 1}. {GROUP_VI.get(c['group'], c['group'])} {DIR_VI[c['dir']]} {c['t']:.0f}s {mk}",
               fill=col, font=f)
        key.append({"n": j + 1, "track": c["key"], "class": c["class"], "dir": c["dir"], "t": round(c["t"], 2), "mark": c["mark"]})
    y0 = head + nrow(len(items)) * (cell + 22)
    d.text((8, y0 + 8), f"nhãn tay mà máy không đếm (hoặc đếm sai lớp): {len(missed)} — ảnh cắt ở đường kẻ, đúng lúc xe qua",
           fill=(255, 255, 255), font=fb)
    for j, l in enumerate(missed):
        img = grab(a.video, l["t"], vw, vh)
        x, y = line_point(clip["line"], l.get("along", 0.5), vw, vh)
        r = 0.14 * min(vw, vh)
        crop = img.crop((max(0, x - r), max(0, y - 1.5 * r), min(vw, x + r), min(vh, y + 0.5 * r)))
        dc = ImageDraw.Draw(crop)
        (ax, ay), (bx, by) = [(p["x"] * vw - max(0, x - r), p["y"] * vh - max(0, y - 1.5 * r)) for p in clip["line"]["points"]]
        dc.line([(ax, ay), (bx, by)], fill=(255, 40, 40), width=3)
        crop.thumbnail((cell - 8, cell - 8))
        cx, cy = (j % cols) * cell, y0 + head + (j // cols) * (cell + 22)
        col = WRONG if l.get("wrongly") else BAD
        d.rectangle([cx + 1, cy + 1, cx + cell - 2, cy + cell - 2], outline=col, width=3)
        sheet.paste(crop, (cx + (cell - crop.width) // 2, cy + (cell - crop.height) // 2))
        what = f"sai lớp ({GROUP_VI.get(l['wrongly'])})" if l.get("wrongly") else "THIẾU"
        d.text((cx + 4, cy + cell + 2), f"{GROUP_VI.get(l['group'], l['group'])} {DIR_VI[l['dir']]} {l['t']:.1f}s {what}",
               fill=col, font=f)
        key.append({"missed": True, "class": l["class"], "dir": l["dir"], "t": l["t"], "wrongly": l.get("wrongly")})
    sheet.save(a.out, quality=85)
    with open(a.out.rsplit(".", 1)[0] + ".json", "w") as fh:
        json.dump(key, fh, indent=1, ensure_ascii=False)
    print(f"{a.out}: {len(items)} counted (ok {nok}, wrong class {nwr}, extra {nex}), {len(missed)} missed")


def cmd_audit(a):
    if a.truth:
        return cmd_audit_truth(a)
    frames = load_frames(a.tracks)
    finished = {}
    for fr in frames:
        for o in fr.get("objects") or []:
            finished[o["key"]] = o
    best = {}  # track id -> (area, frame index, box, w, h)
    for k, fr in enumerate(frames):
        for t in fr["tracks"]:
            if t["id"] not in finished or t.get("lost"):
                continue
            x1, y1, x2, y2 = t["box"]
            area = (x2 - x1) * (y2 - y1)
            if area > best.get(t["id"], (0,))[0]:
                best[t["id"]] = (area, k, t["box"], fr["w"], fr["h"])
    ids = sorted(best)
    random.Random(a.seed).shuffle(ids)
    ids = sorted(ids[: a.n], key=lambda i: best[i][1])
    vw, vh = probe(a.video)
    cell, cols = 200, 8
    rows = (len(ids) + cols - 1) // cols
    sheet = Image.new("RGB", (cols * cell, rows * (cell + 24)), (20, 20, 20))
    d = ImageDraw.Draw(sheet)
    f = font(15)
    key = []
    for j, tid in enumerate(ids):
        _, k, (x1, y1, x2, y2), fw, fh = best[tid]
        t = k / a.fps
        raw = subprocess.check_output(["ffmpeg", "-v", "error", "-ss", f"{t:.3f}", "-i", a.video, "-frames:v", "1",
                                       "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"])
        img = Image.frombytes("RGB", (vw, vh), raw[: vw * vh * 3])
        sx, sy = vw / fw, vh / fh
        pad = 0.15 * max(x2 - x1, y2 - y1)
        crop = img.crop((max(0, (x1 - pad) * sx), max(0, (y1 - pad) * sy), min(vw, (x2 + pad) * sx), min(vh, (y2 + pad) * sy)))
        crop.thumbnail((cell, cell))
        cx, cy = (j % cols) * cell, (j // cols) * (cell + 24)
        sheet.paste(crop, (cx + (cell - crop.width) // 2, cy + (cell - crop.height) // 2))
        o = finished[tid]
        label = f"{j + 1}. {o['class']} ({o.get('dir', 'pass')})"
        d.text((cx + 4, cy + cell + 3), label, fill=COLOURS.get(o["class"], (255, 255, 255)), font=f)
        key.append({"n": j + 1, "track": tid, "class": o["class"], "dir": o.get("dir"), "t": round(t, 1)})
    sheet.save(a.out, quality=88)
    with open(a.out.rsplit(".", 1)[0] + ".json", "w") as fh:
        json.dump(key, fh, indent=1)
    print(f"{a.out}: {len(ids)} objects of {len(finished)}")


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest="cmd", required=True)
    for name in ("video", "audit"):
        s = sub.add_parser(name)
        s.add_argument("video")
        s.add_argument("tracks")
        s.add_argument("--fps", type=int, default=10)
        s.add_argument("--out", required=True)
    v = sub.choices["video"]
    v.add_argument("--filter")
    for x in (v, sub.choices["audit"]):
        x.add_argument("--truth", help="hand labels: core/internal/ai/eval/testdata/<clip>.json")
        x.add_argument("--events", help="vnvr-ai's stdout for the same run (needed with --truth)")
    v.add_argument("--start", type=float, default=0)
    v.add_argument("--seconds", type=float, default=0)
    au = sub.choices["audit"]
    au.add_argument("--n", type=int, default=48)
    au.add_argument("--seed", type=int, default=1)
    a = p.parse_args()
    {"video": cmd_video, "audit": cmd_audit}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())
