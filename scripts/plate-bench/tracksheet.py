# Proof sheet of a Go run: per track the vehicle picture, the plate crop and
# the read. usage: tracksheet.py <go run dir> <out prefix> [labels json]
import sys, json, os
from PIL import Image, ImageDraw, ImageFont
d, out = sys.argv[1], sys.argv[2]
lab = json.load(open(sys.argv[3])) if len(sys.argv) > 3 and os.path.exists(sys.argv[3]) else {}
rows = [json.loads(l) for l in open(d + '/plates.jsonl')]
rows.sort(key=lambda r: r['track'])
try: font = ImageFont.truetype('/System/Library/Fonts/Menlo.ttc', 15)
except Exception: font = None
cols, cw, ch, per = 4, 450, 210, 24
col = {'high': (60, 200, 90), 'medium': (240, 190, 40), 'low': (240, 120, 40), 'unreadable': (170, 170, 170)}
pages = 0
for p in range(0, len(rows), per):
    rs = rows[p:p + per]; n = (len(rs) + cols - 1) // cols
    sh = Image.new('RGB', (cols * cw, n * ch), (40, 40, 40)); dr = ImageDraw.Draw(sh)
    for i, r in enumerate(rs):
        x, y = (i % cols) * cw, (i // cols) * ch
        if r.get('vehicle') and os.path.exists(f"{d}/{r['vehicle']}"):
            v = Image.open(f"{d}/{r['vehicle']}"); v.thumbnail((200, 160)); sh.paste(v, (x + 4, y + 44))
        if r.get('crop') and os.path.exists(f"{d}/{r['crop']}"):
            c = Image.open(f"{d}/{r['crop']}"); w, h = c.size; s = min(230 / w, 150 / h); c = c.resize((int(w * s), int(h * s)), Image.BICUBIC); sh.paste(c, (x + 212, y + 44))
        conf = r['confidence']; txt = r.get('display') or r.get('text') or ('(' + (r['alts'][0]['text'] if r.get('alts') else '-') + ')')
        dr.text((x + 4, y + 4), f"T{r['track']} {r['class'][:5]} {r.get('w',0)}x{r.get('h',0)} looks {r.get('tried',0)}", fill='white', font=font)
        dr.text((x + 4, y + 22), f"{txt}  {conf} {r.get('score',0):.2f}", fill=col.get(conf, 'white'), font=font)
        t = lab.get(str(r['track']))
        if t: dr.text((x + 300, y + 4), f"= {t}", fill='cyan', font=font)
    sh.save(f'{out}_{p // per}.jpg', quality=85); pages += 1
print(len(rows), 'tracks', pages, 'pages')
