"""Put the small icon PNGs into icon.ico (16/24/32/48) and icon.icns (16/32), keeping the larger layers."""
import struct, sys
src, icons = sys.argv[1], sys.argv[2]
rd = lambda p: open(p, 'rb').read()

d = rd(f'{icons}/icon.ico'); n = struct.unpack('<H', d[4:6])[0]; layers = {}
for i in range(n):
    e = d[6 + 16 * i:22 + 16 * i]; w = e[0] or 256; size, off = struct.unpack('<II', e[8:16]); layers[w] = d[off:off + size]
for p in (16, 24, 32, 48): layers[p] = rd(f'{src}/{p}x{p}.png')
sizes = sorted(layers); off = 6 + 16 * len(sizes); ents = body = b''
for w in sizes:
    b = layers[w]; ents += struct.pack('<BBBBHHII', w % 256, w % 256, 0, 0, 1, 32, len(b), off + len(body)); body += b
open(f'{icons}/icon.ico', 'wb').write(struct.pack('<HHH', 0, 1, len(sizes)) + ents + body)

# icon.icns: 16 and 32 px (and 16@2x) as PNG layers (icp4, icp5, ic11) from the small icon; the larger layers stay.
# AppKit decodes these layers to exactly the same pixels as the PNG files (checked with NSImage).
d = rd(f'{icons}/icon.icns'); i = 8; chunks = []
while i < len(d):
    t = d[i:i + 4]; n = struct.unpack('>I', d[i + 4:i + 8])[0]; chunks.append((t, d[i + 8:i + n])); i += n
drop = (b'is32', b's8mk', b'il32', b'l8mk', b'ic04', b'ic05', b'ic11', b'icp4', b'icp5')
chunks = [(b'icp4', rd(f'{src}/16x16.png')), (b'icp5', rd(f'{src}/32x32.png')), (b'ic11', rd(f'{src}/32x32.png'))] + [c for c in chunks if c[0] not in drop]
body = b''.join(t + struct.pack('>I', 8 + len(b)) + b for t, b in chunks)
open(f'{icons}/icon.icns', 'wb').write(b'icns' + struct.pack('>I', 8 + len(body)) + body)
