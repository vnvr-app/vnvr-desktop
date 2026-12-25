import json,numpy as np
from collections import defaultdict
from PIL import Image,ImageDraw,ImageFont
import eval_cp as E
E1=E.en; fam=sorted(E1)[:12:3]; P=defaultdict(list)
for x,(s,p,f,e) in E.load(2):
    if x['found']: P[(s,p)].append((x,f))
paths=[l.rstrip('\n').split('\t') for l in open('data/cp2.txt')]; path1=[l.rstrip('\n').split('\t') for l in open('data/cp1.txt')]
def crop(path,box):
    im=Image.open(path).convert('RGB'); x1,y1,x2,y2=map(int,box.split(',')); h=(y2-y1)*2//3
    return im.crop((x1,y1,x2,y1+h)).resize((132,150))
look={(m[0],m[1],m[2]):p for p,m in zip(paths,[json.loads(l) for l in open('data/cp2.txt.meta')])}
l1={id(x):path1[i] for i,(x,_) in enumerate(E.A)}
F=ImageFont.truetype('/System/Library/Fonts/Supplemental/Arial Unicode.ttf',15)
rows=[]
G=[np.array([x['vec']['sface'] for x in E1[p]]) for p in fam]
def ans(xs):
    ms=[]
    for x,_ in xs:
        v=np.array(x['vec']['sface']); sc=[np.sort(g@v)[-3:].mean() for g in G]; o=np.argsort(sc); ms.append((fam[o[-1]],sc[o[-1]],sc[o[-2]]))
    return E.decide(ms,.5,.42,.08,3)+(max(m[1] for m in ms),)
for p in fam: rows.append(('Người nhà '+p,E1[p][0],[(k,P[k]) for k in sorted(P) if k[1]==p][:5]))
vis=[p for p in sorted({k[1] for k in P}) if p not in fam][:4]
for p in vis: rows.append(('Khách '+p,None,[(k,P[k]) for k in sorted(P) if k[1]==p][:5]))
W=Image.new('RGB',(150+6*150,40+len(rows)*200),'white'); d=ImageDraw.Draw(W); d.text((10,10),'Trái: ảnh đăng ký (tháng 4). Phải: camera ngoài trời, 4–6 tuần sau. Ngưỡng 0,50',fill='black',font=F)
for r,(n,e,ps) in enumerate(rows):
    y=40+r*200; d.text((6,y+4),n,fill='black',font=F)
    if e is not None: W.paste(crop(*l1[id(e)]),(150,y))
    for c,(k,xs) in enumerate(ps):
        x,f=max(xs,key=lambda t:t[0]['eyes']); W.paste(crop(*look[(k[0],k[1],f)]),(300+c*150,y))
        l,i,s=ans(xs); t={2:'CHẮC '+str(i),1:'Chưa chắc '+str(i),0:'Không khớp'}[l]; good=(l==2 and i==k[1]) if e is not None else l==0
        d.text((300+c*150,y+153),t,fill='green' if good else ('red' if l==2 else '#b06000'),font=F); d.text((300+c*150,y+172),f'điểm {s:.2f}',fill='gray',font=F)
W.save('out/door-camera.jpg',quality=88)
