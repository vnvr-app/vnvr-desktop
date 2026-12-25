# Family simulation: 4 enrolled people x 5 pictures; everybody else is a visitor.
import json,sys,os,numpy as np
D='data/'
def load(e):
    r=[json.loads(l) for l in open(D+f'lfw_{e}.jsonl')]
    return {x['path']:x for x in r}
clear=load(0); rng=np.random.default_rng(7)
who=lambda p:os.path.basename(os.path.dirname(p))
for e in sys.argv[1:]:
    q=load(e)
    for m in('sface','aura'):
        ids={}
        for p,x in clear.items():
            if x['found']: ids.setdefault(who(p),[]).append(p)
        many=[i for i in ids if len(ids[i])>=8]
        QV={p:np.array(x['vec'][m]) for p,x in q.items() if x['found']}
        CV={p:np.array(x['vec'][m]) for p,x in clear.items() if x['found']}
        qp=list(QV); QM=np.stack([QV[p] for p in qp]); qw=np.array([who(p) for p in qp])
        gen=[];imp=[];leads=[];miss=0;tot=0
        for t in range(150):
            fam=rng.choice(many,4,replace=False); S=[];used=set()
            for f in fam:
                en=ids[f][:5]; used|=set(en)
                s=np.sort(QM@np.stack([CV[p] for p in en]).T,axis=1)[:,-3:].mean(1); S.append(s)
            S=np.stack(S,1); best=S.argmax(1); so=np.sort(S,1); sc=so[:,-1]; ld=sc-np.maximum(so[:,-2],0)
            isfam=np.isin(qw,fam)
            for k in np.where(isfam)[0]:
                if qp[k] in used: continue
                gen.append((sc[k],ld[k],fam[best[k]]==qw[k]))
            tot+=sum(1 for f in fam for p in ids[f][5:]); 
            imp.append(np.stack([sc[~isfam],ld[~isfam]],1))
        g=np.array(gen,float); I=np.concatenate(imp)
        found=len(g)/tot
        out=[]
        for far in (1/200,1/1000,1/10000):
            t=np.quantile(I[:,0],1-far)
            ok=((g[:,0]>=t)&(g[:,2]>0)).sum()/tot; bad=((g[:,0]>=t)&(g[:,2]==0)).sum()/tot
            out.append(f'1/{round(1/far)}: thr {t:.3f} found {100*ok:.1f}% wrong-member {100*bad:.2f}%')
        print(f'eyes {e:>3} {m:6} face seen {100*found:.1f}% |',' | '.join(out))
