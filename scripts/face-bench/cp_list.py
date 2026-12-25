# Lines for vnvr-ai-face: every 6th frame (5 fps, as the app), one box around each labelled head.
import re,sys,os,json
X='data/cp/x/'
out=open(sys.argv[1],'w'); meta=open(sys.argv[1]+'.meta','w'); n=0
for seq in sys.argv[2:]:
    xml=open(X+f'groundtruth/{seq}.xml').read(); d=seq
    base=next((r for r,_,fs in os.walk(X+d) if sum(f.endswith('.jpg') for f in fs)>50),None)
    if not base: print('no frames',seq); continue
    for fr,body in re.findall(r'<frame number="(\d+)">(.*?)</frame>',xml,re.S):
        if int(fr)%6: continue
        for pid,l,r in re.findall(r'<person id="(\d+)">\s*(<leftEye[^>]*>)\s*(<rightEye[^>]*>)',body):
            x1,y1=map(int,re.findall(r'"(-?\d+)"',l)); x2,y2=map(int,re.findall(r'"(-?\d+)"',r))
            e=max(8,((x1-x2)**2+(y1-y2)**2)**.5); cx,cy=(x1+x2)/2,(y1+y2)/2
            p=f'{base}/{fr}.jpg'
            if not os.path.exists(p): continue
            box=[int(cx-2.6*e),int(cy-3*e),int(cx+2.6*e),int(cy+6*e)]
            out.write(p+'\t'+','.join(map(str,box))+'\n'); meta.write(json.dumps([seq,pid,int(fr),e])+'\n'); n+=1
print(n)
