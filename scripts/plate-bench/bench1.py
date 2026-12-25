# Stage 1 of the plate bench: frames -> vehicles (YOLOX tiny) -> plates
# (open-image-models detector) -> plate crops on disk + crops.jsonl.
# usage: bench1.py <models dir> <video> <out dir> [fps]
import sys, os, json, subprocess
import numpy as np, onnxruntime as ort
from PIL import Image

MD, VID, OUT = sys.argv[1], sys.argv[2], sys.argv[3]
FPS = float(sys.argv[4]) if len(sys.argv) > 4 else 2
os.makedirs(OUT, exist_ok=True)
name = os.path.splitext(os.path.basename(VID))[0]

yolox = ort.InferenceSession(MD + '/yolox_tiny.onnx')
dets = {k: ort.InferenceSession(MD + f'/yolo-v9-{k}-license-plates-end2end.onnx') for k in ['t-384', 's-608']}
VEH = {2: 'car', 3: 'motorcycle', 5: 'bus', 7: 'truck'}

def frames():
    p = subprocess.run(['ffmpeg', '-loglevel', 'error', '-i', VID, '-vf',
        f"fps={FPS},scale='if(gt(iw,ih),min(1920,iw),-2)':'if(gt(iw,ih),-2,min(1920,ih))'",
        '-f', 'rawvideo', '-pix_fmt', 'rgb24', 'pipe:1'], capture_output=True)
    pr = subprocess.run(['ffprobe', '-v', 'error', '-select_streams', 'v:0', '-show_entries', 'stream=width,height',
        '-of', 'csv=p=0', VID], capture_output=True, text=True).stdout.strip().split(',')
    w, h = int(pr[0]), int(pr[1])
    s = min(1, 1920 / max(w, h)); w2, h2 = int(round(w * s)), int(round(h * s))
    w2 -= w2 % 2; h2 -= h2 % 2
    buf = p.stdout; n = w2 * h2 * 3
    for i in range(len(buf) // n):
        yield i, np.frombuffer(buf[i*n:(i+1)*n], np.uint8).reshape(h2, w2, 3)

def yolox_det(img, size=416):
    h, w = img.shape[:2]; r = min(size / h, size / w)
    im = np.asarray(Image.fromarray(img).resize((int(w*r), int(h*r)), Image.BILINEAR))
    pad = np.full((size, size, 3), 114, np.float32); pad[:im.shape[0], :im.shape[1]] = im[:, :, ::-1]
    out = yolox.run(None, {yolox.get_inputs()[0].name: pad.transpose(2, 0, 1)[None]})[0][0]
    grids, strides = [], []
    for s in (8, 16, 32):
        g = size // s; yv, xv = np.meshgrid(np.arange(g), np.arange(g), indexing='ij')
        grids.append(np.stack([xv, yv], 2).reshape(-1, 2)); strides.append(np.full((g*g, 1), s))
    grids = np.concatenate(grids); strides = np.concatenate(strides)
    xy = (out[:, :2] + grids) * strides; wh = np.exp(out[:, 2:4]) * strides
    sc = out[:, 4:5] * out[:, 5:]
    res = []
    for c in VEH:
        m = sc[:, c] > 0.35
        if not m.any(): continue
        b = np.concatenate([xy[m] - wh[m]/2, xy[m] + wh[m]/2], 1) / r; s_ = sc[m, c]
        for i in nms(b, s_, 0.45): res.append((VEH[c], float(s_[i]), b[i]))
    return res

def nms(b, s, th):
    o = s.argsort()[::-1]; keep = []
    while len(o):
        i = o[0]; keep.append(i)
        xx1 = np.maximum(b[i,0], b[o[1:],0]); yy1 = np.maximum(b[i,1], b[o[1:],1])
        xx2 = np.minimum(b[i,2], b[o[1:],2]); yy2 = np.minimum(b[i,3], b[o[1:],3])
        inter = np.clip(xx2-xx1, 0, None) * np.clip(yy2-yy1, 0, None)
        a = (b[o[1:],2]-b[o[1:],0])*(b[o[1:],3]-b[o[1:],1]); ai = (b[i,2]-b[i,0])*(b[i,3]-b[i,1])
        o = o[1:][inter / (a + ai - inter + 1e-9) < th]
    return keep

def plate_det(sess, img):
    size = sess.get_inputs()[0].shape[2]; h, w = img.shape[:2]; r = min(size/h, size/w)
    nw, nh = int(round(w*r)), int(round(h*r)); dw, dh = (size-nw)/2, (size-nh)/2
    im = np.asarray(Image.fromarray(img).resize((nw, nh), Image.BILINEAR))
    pad = np.full((size, size, 3), 114, np.uint8)
    top, left = int(round(dh-0.1)), int(round(dw-0.1)); pad[top:top+nh, left:left+nw] = im
    x = (pad.astype(np.float32)/255).transpose(2, 0, 1)[None]
    out = sess.run(None, {'images': x})[0]
    res = []
    for row in out:
        if row[6] < 0.3: continue
        x1, y1, x2, y2 = (row[1]-left)/r, (row[2]-top)/r, (row[3]-left)/r, (row[4]-top)/r
        res.append((float(row[6]), [x1, y1, x2, y2]))
    return res

log = open(os.path.join(OUT, 'crops.jsonl'), 'a')
nveh = 0
for fi, img in frames():
    H, W = img.shape[:2]
    for cls, vs, vb in yolox_det(img):
        x1, y1, x2, y2 = [int(v) for v in vb]
        x1, y1 = max(0, x1), max(0, y1); x2, y2 = min(W, x2), min(H, y2)
        if y2 - y1 < 80 or x2 - x1 < 40: continue
        nveh += 1
        crop = img[y1:y2, x1:x2]
        for k, sess in dets.items():
            ps = plate_det(sess, crop)
            if not ps: continue
            ps.sort(key=lambda p: -p[0]); s, pb = ps[0]
            px1, py1, px2, py2 = pb
            mw, mh = (px2-px1)*0.06, (py2-py1)*0.10
            ax1, ay1 = int(max(0, x1+px1-mw)), int(max(0, y1+py1-mh))
            ax2, ay2 = int(min(W, x1+px2+mw)), int(min(H, y1+py2+mh))
            if ax2-ax1 < 8 or ay2-ay1 < 6: continue
            fn = f'{name}_f{fi:04d}_{x1}_{y1}_{k}.png'
            Image.fromarray(img[ay1:ay2, ax1:ax2]).save(os.path.join(OUT, fn))
            log.write(json.dumps({'file': fn, 'video': name, 'frame': fi, 'det': k, 'class': cls,
                'vbox': [x1, y1, x2, y2], 'pbox': [ax1, ay1, ax2, ay2], 'pscore': s}) + '\n')
print(name, 'vehicles>=80px:', nveh)
