# Supersampled downsample for app icons; used by build-small-icons.sh.
# Supersampled render: resvg at 16x, then exact box filter in premultiplied space.
import sys, numpy as np
from PIL import Image
src, px, dst = sys.argv[1], int(sys.argv[2]), sys.argv[3]
a = np.asarray(Image.open(src).convert('RGBA'), dtype=np.float64)
f = a.shape[0] // px; assert a.shape[0] == px * f
al = a[..., 3:4] / 255.0
pm = np.concatenate([a[..., :3] * al, a[..., 3:4]], axis=2)
pm = pm.reshape(px, f, px, f, 4).mean(axis=(1, 3))
alpha = pm[..., 3:4]
rgb = np.where(alpha > 0, pm[..., :3] / np.maximum(alpha / 255.0, 1e-9), 0)
out = np.clip(np.rint(np.concatenate([rgb, alpha], axis=2)), 0, 255).astype(np.uint8)
Image.fromarray(out, 'RGBA').save(dst, optimize=True)
