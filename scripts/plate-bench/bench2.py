# Stage 2: OCR variants on the plate crops; writes reads.jsonl.
# usage: bench2.py <models dir> <crops dir> [prep]
import sys, os, json, re, time
import numpy as np, onnxruntime as ort
from PIL import Image, ImageOps

MD, D = sys.argv[1], sys.argv[2]
PREP = sys.argv[3] if len(sys.argv) > 3 else 'none'
ALPHA = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ_'
cct = {k: ort.InferenceSession(f'{MD}/cct_{k}_v2_global.onnx') for k in ['s', 'xs']}
pp = ort.InferenceSession(f'{MD}/en_PP-OCRv3_rec_infer.onnx')
ppchars = [''] + pp.get_modelmeta().custom_metadata_map['character'].split('\n') + [' ']
T = {}

def prep(im):
    if PREP in ('autocontrast', 'both'):
        im = ImageOps.autocontrast(im, cutoff=2)
    return im

def cct_read(k, im):
    x = np.asarray(prep(im).convert('RGB').resize((128, 64), Image.BILINEAR), np.uint8)[None]
    t = time.perf_counter(); out = cct[k].run(['plate'], {'input': x})[0][0]; T.setdefault('cct-'+k, []).append(time.perf_counter()-t)
    idx = out.argmax(1); p = out.max(1)
    s = ''.join(ALPHA[i] for i in idx); probs = [float(v) for v, i in zip(p, idx) if ALPHA[i] != '_']
    return s.replace('_', ''), probs

def pp_read(im):
    im = prep(im).convert('RGB'); w, h = im.size; nw = max(16, min(320, int(48 * w / h)))
    x = np.asarray(im.resize((nw, 48), Image.BILINEAR), np.float32)[:, :, ::-1] / 255
    x = ((x - 0.5) / 0.5).transpose(2, 0, 1)[None]
    t = time.perf_counter(); out = pp.run(None, {'x': x})[0][0]; T.setdefault('pp', []).append(time.perf_counter()-t)
    idx = out.argmax(1); p = out.max(1); s, probs, last = '', [], 0
    for i, v in zip(idx, p):
        if i != last and i != 0:
            c = ppchars[i] if i < len(ppchars) else ''
            if c.isalnum(): s += c.upper(); probs.append(float(v))
        last = i
    return s, probs

def rows(im):
    w, h = im.size
    return [im.crop((0, 0, w, int(h * 0.55))), im.crop((0, int(h * 0.45), w, h))]

def two_row(im):
    w, h = im.size
    return w / h < 2.2

out = open(f'{D}/reads-{PREP}.jsonl', 'w')
# crops-lab.jsonl (only the crops of labelled groups) when present.
src = f'{D}/crops-lab.jsonl' if os.path.exists(f'{D}/crops-lab.jsonl') else f'{D}/crops.jsonl'
for l in open(src):
    r = json.loads(l)
    im = Image.open(f"{D}/{r['file']}")
    rd = {}
    rd['cct-s'] = cct_read('s', im)
    rd['cct-xs'] = cct_read('xs', im)
    if two_row(im):
        a, b = rows(im)
        ra, rb = cct_read('s', a), cct_read('s', b); rd['cct-s-split'] = (ra[0] + rb[0], ra[1] + rb[1])
        pa, pb = pp_read(a), pp_read(b); rd['pp-rows'] = (pa[0] + pb[0], pa[1] + pb[1])
    else:
        rd['cct-s-split'] = rd['cct-s']; rd['pp-rows'] = pp_read(im)
    r['reads'] = {k: {'text': v[0], 'probs': v[1]} for k, v in rd.items()}
    r['tworow'] = two_row(im)
    out.write(json.dumps(r) + '\n')
print({k: f'{1000*np.mean(v):.2f} ms' for k, v in T.items()})
