# One "pass" = one person in one camera recording. Families of 4 are enrolled
# from 5 frames of P1E_S1 (frontal camera); everyone else is a visitor.
import json,sys,numpy as np
from collections import defaultdict
D='data/'; rng=np.random.default_rng(3)
def load(k):
    a=[json.loads(l) for l in open(D+f'cp{k}.jsonl')]; m=[json.loads(l) for l in open(D+f'cp{k}.txt.meta')]
    assert len(a)==len(m),(len(a),len(m)); return list(zip(a,m))
A=load(1); en=defaultdict(list)
for x,(s,p,f,e) in A:
    if x['found'] and s=='P1E_S1_C1': en[p].append(x)
en={p:sorted(v,key=lambda x:-x['eyes']*(1-min(x['turn'],1)))[:5] for p,v in en.items() if len(v)>=5}
print('enrolled people available',len(en))
def decide(ms,sure,maybe,margin,faces):
    by=defaultdict(list)
    for i,s,n in ms:
        if s>=maybe: by[i].append((s,n))
    if not by: return 0,None
    i=max(by,key=lambda k:(len(by[k]),sum(s for s,_ in by[k]))); v=by[i]
    sc=np.mean([s for s,_ in v]); ld=np.mean([s-max(n,0) for s,n in v])
    return (2 if len(v)>=faces and 2*len(v)>len(ms) and sc>=sure and ld>=margin else 1),i
if __name__=='__main__':
  for name,keys in (('same day, P1E_S3',[3]),('1 month+, P2E_S1',[2])):
      P=defaultdict(list)
      for k in keys:
          for x,(s,p,f,e) in load(k):
              P[(s,p)]
              if x['found']: P[(s,p)].append(x)
      cams=sorted({s for s,_ in P}); print('==',name,'passes',len(P),'people',len({p for _,p in P}),'enrolled among them',len({p for _,p in P}&set(en)))
      for m in ('sface','aura'):
          for sure in ((.35,.40,.45,.50) if m=='sface' else (.25,.30,.35,.40)):
              ok=maybe=mem=wrong=vis=wm=0; bycam=defaultdict(lambda:[0,0])
              for t in range(300):
                  r=np.random.default_rng(t); fam=r.choice(sorted(en),4,replace=False)
                  G=[np.array([x['vec'][m] for x in en[p]]) for p in fam]
                  for (s,p),xs in P.items():
                      ms=[]
                      for x in xs:
                          v=np.array(x['vec'][m]); sc=[np.sort(g@v)[-3:].mean() for g in G]; o=np.argsort(sc)
                          ms.append((fam[o[-1]],sc[o[-1]],sc[o[-2]]))
                      l,i=decide(ms,sure,sure-.08,.08,3)
                      if p in fam:
                          mem+=1; g=l==2 and i==p; ok+=g; wm+=l==2 and i!=p; maybe+=l==1; bycam[s][0]+=g; bycam[s][1]+=1
                      else: vis+=1; wrong+=l==2
              print(f'{m:5} sure {sure:.2f}: named right {100*ok/mem:5.1f}% maybe {100*maybe/mem:4.1f}% | visitor named {100*wrong/vis:.2f}% ({wrong}/{vis}) | other member {100*wm/mem:.2f}% |',' '.join(f"{k[4:]}:{100*a/b:.0f}" for k,(a,b) in sorted(bycam.items())))
