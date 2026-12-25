# Group plate crops into vehicles (IoU of vehicle boxes in consecutive
# sampled frames), pick the biggest crop of each, write groups.json and
# labelling sheets (no OCR shown, to avoid anchoring the labeller).
import sys, json, os
from PIL import Image, ImageDraw
D = sys.argv[1]
rows = [json.loads(l) for l in open(f'{D}/crops.jsonl')]

def iou(a, b):
    x1, y1 = max(a[0], b[0]), max(a[1], b[1]); x2, y2 = min(a[2], b[2]), min(a[3], b[3])
    i = max(0, x2-x1) * max(0, y2-y1); u = (a[2]-a[0])*(a[3]-a[1]) + (b[2]-b[0])*(b[3]-b[1]) - i
    return i / u if u else 0

groups = []  # {video, last_frame, vbox, crops:[...]}
open_by_video = {}
for r in sorted(rows, key=lambda r: (r['video'], r['frame'])):
    gs = open_by_video.setdefault(r['video'], [])
    best, bi = None, 0.25
    for g in gs:
        if 0 <= r['frame'] - g['last'] <= 2:
            v = iou(g['vbox'], r['vbox'])
            if v > bi: best, bi = g, v
    if best is None:
        best = {'id': len(groups), 'video': r['video'], 'last': r['frame'], 'vbox': r['vbox'], 'crops': []}
        groups.append(best); gs.append(best)
    if r['frame'] != best['last'] or True:
        best['last'], best['vbox'] = r['frame'], r['vbox']
    best['crops'].append(r['file'])

def size(f):
    w, h = Image.open(f'{D}/{f}').size
    return w * h

out = []
for g in groups:
    big = max(g['crops'], key=size)
    w, h = Image.open(f'{D}/{big}').size
    out.append({'id': g['id'], 'video': g['video'], 'best': big, 'w': w, 'h': h, 'crops': g['crops']})
json.dump(out, open(f'{D}/groups.json', 'w'))
# Sheets of groups whose best crop is at least 36 px wide.
lab = [g for g in out if g['w'] >= 36]
print(len(out), 'groups,', len(lab), 'with a crop >= 36 px')
cols, cw, ch, per = 5, 360, 170, 40
for p in range(0, len(lab), per):
    gs = lab[p:p+per]; n = (len(gs)+cols-1)//cols
    sh = Image.new('RGB', (cols*cw, n*ch), (60, 60, 60)); dr = ImageDraw.Draw(sh)
    for i, g in enumerate(gs):
        im = Image.open(f"{D}/{g['best']}"); w, h = im.size; s = min((cw-8)/w, (ch-22)/h)
        im = im.resize((max(1, int(w*s)), max(1, int(h*s))), Image.LANCZOS)
        x, y = (i % cols)*cw, (i//cols)*ch
        sh.paste(im, (x+4, y+20)); dr.text((x+4, y+4), f"G{g['id']}  {g['w']}x{g['h']}  n={len(g['crops'])}", fill='yellow')
    sh.save(f'{D}/label_{p//per:02d}.jpg', quality=88)
