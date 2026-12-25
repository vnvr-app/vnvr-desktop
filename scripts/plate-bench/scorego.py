# Score Go runs against per-track labels. usage: scorego.py <go dir>...
import sys, json, os, collections
def lev(a, b):
    p = list(range(len(b)+1))
    for i, ca in enumerate(a, 1):
        c = [i]
        for j, cb in enumerate(b, 1): c.append(min(p[j]+1, c[j-1]+1, p[j-1]+(ca != cb)))
        p = c
    return p[-1]
T = collections.Counter(); conf = collections.defaultdict(lambda: [0, 0])
for d in sys.argv[1:]:
    lf = f'{d}/labels.json'
    if not os.path.exists(lf): continue
    lab = json.load(open(lf)); v = collections.Counter()
    for l in open(f'{d}/plates.jsonl'):
        r = json.loads(l); want = lab.get(str(r['track']))
        if want is None: v['unlabelled'] += 1; continue
        v['tracks'] += 1
        if want in ('?', 'x'):
            v['nohuman'] += 1
            if r['text'] and r['confidence'] in ('high', 'medium'): v['falseconf'] += 1
            continue
        v['readable'] += 1; got = r['text']; alts = [a['text'] for a in r.get('alts') or []]
        v['detected'] += bool(r.get('crop'))
        v['exact'] += got == want
        v['le1'] += bool(got) and lev(got, want) <= 1
        v['search'] += any(lev(t, want) <= 1 for t in [got] + alts if t)
        c = r['confidence']; conf[c][0] += 1; conf[c][1] += got == want
    print(os.path.basename(d), dict(v)); T.update(v)
n = T['readable']
print('TOTAL', dict(T))
print(f"readable {n}: detected {T['detected']/n:.0%}, exact {T['exact']/n:.0%}, <=1 edit {T['le1']/n:.0%}, findable (text or alt <=1) {T['search']/n:.0%}")
for c, (k, ok) in conf.items(): print(f'  {c:10s} {k:3d} tracks, exact {ok}/{k}')
